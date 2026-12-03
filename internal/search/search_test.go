package search

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestIsSkippedPathCrossPlatform(t *testing.T) {
	home := testutil.SetTempHome(t)

	cases := []struct {
		name       string
		path       string
		darwinOnly bool
		want       bool
	}{
		{"normal_project", filepath.Join(home, "work", "myapp"), false, false},
		{"node_modules", filepath.Join(home, "work", "node_modules", "pkg"), false, true},
		{"darwin_private_tmp_project", "/private/tmp/myproj", true, false},
		{"darwin_private_tmp_node_modules", "/private/tmp/myproj/node_modules", true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.darwinOnly && runtime.GOOS != "darwin" {
				t.Skip("macOS-specific path test")
			}
			if got := isSkippedPath(tc.path); got != tc.want {
				t.Fatalf("isSkippedPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestResolveQueryAndDepthDiscovery(t *testing.T) {
	home := testutil.SetupEnv(t)

	projA := filepath.Join(home, "team1", "api")
	projB := filepath.Join(home, "team2", "api")
	projDeep := filepath.Join(home, "a", "b", "c", "d", "deep")
	for _, p := range []string{projA, projB, projDeep} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := retasign.WriteSignature(p); err != nil {
			t.Fatal(err)
		}
	}

	discovered4 := scanHomeForProjects(home, 4)
	if _, ok := discovered4[paths.ResolveAbs(projA)]; !ok {
		t.Fatal("expected projA at depth 2")
	}
	if _, ok := discovered4[paths.ResolveAbs(projDeep)]; ok {
		t.Fatal("projDeep at depth 5 must not be found when maxDepth=4")
	}

	discovered5 := scanHomeForProjects(home, 5)
	if _, ok := discovered5[paths.ResolveAbs(projDeep)]; !ok {
		t.Fatal("expected projDeep when maxDepth=5")
	}

	projects := []string{paths.ResolveAbs(projA), paths.ResolveAbs(projB)}
	for _, tc := range []struct {
		query  string
		status string
		want   string
	}{
		{"api", "jump", paths.ResolveAbs(projA)},
		{"2", "jump", paths.ResolveAbs(projB)},
	} {
		status, matched := resolveQuery(tc.query, projects)
		if status != tc.status || len(matched) != 1 || matched[0] != tc.want {
			t.Fatalf("resolveQuery(%q) = (%q, %v), want (%q, [%s])", tc.query, status, matched, tc.status, tc.want)
		}
	}

	testutil.AssertExitCode(t, Run([]string{"deep"}), 1)
	testutil.AssertExitCode(t, Run([]string{"api"}), 0)

	if got := strings.TrimSpace(testutil.ReadFile(t, jumpFile())); got != paths.ResolveAbs(projA) {
		t.Fatalf("jump file = %q, want %q", got, paths.ResolveAbs(projA))
	}
}

func TestLoadAndValidateCachePrunesDeadAndUnsigned(t *testing.T) {
	home := testutil.SetTempHome(t)

	valid := filepath.Join(home, "valid")
	unsigned := filepath.Join(home, "unsigned")
	missing := filepath.Join(home, "missing")
	for _, p := range []string{valid, unsigned} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sig, err := retasign.WriteSignature(valid)
	if err != nil {
		t.Fatal(err)
	}

	if err := saveProjects([]string{valid, unsigned, missing}); err != nil {
		t.Fatalf("saveProjects failed: %v", err)
	}
	validPaths, idMap := loadAndValidateCache(false)
	if len(validPaths) != 1 || validPaths[0] != paths.ResolveAbs(valid) {
		t.Fatalf("expected only valid project, got %v", validPaths)
	}
	if idMap[paths.ResolveAbs(valid)] != sig {
		t.Fatalf("unexpected signature id: %v", idMap)
	}
}

func TestSearchCLIRegisterPartialMenuAndCachePrompt(t *testing.T) {
	home := testutil.SetupEnv(t)

	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"bad_flag", []string{"--bad"}, 2},
		{"extra_arg", []string{"a", "b"}, 2},
	} {
		t.Run("CLI/"+tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	candidates := []string{
		filepath.Join(home, "svc-alpha"),
		filepath.Join(home, "svc-beta"),
		filepath.Join(home, "gamma"),
	}
	queryCases := []struct {
		name       string
		query      string
		wantStatus string
		wantCount  int
		wantFirst  string
	}{
		{"index_zero", "0", "none", 0, ""},
		{"index_oob", "99", "none", 0, ""},
		{"unique_partial", "gam", "jump", 1, candidates[2]},
		{"multi_partial_case_insensitive", "SVC", "menu", 2, ""},
	}
	for _, tc := range queryCases {
		t.Run("resolveQuery/"+tc.name, func(t *testing.T) {
			st, matched := resolveQuery(tc.query, candidates)
			if st != tc.wantStatus || len(matched) != tc.wantCount {
				t.Fatalf("resolveQuery(%q) = (%q, %v), want (%q, len=%d)", tc.query, st, matched, tc.wantStatus, tc.wantCount)
			}
			if tc.wantFirst != "" && matched[0] != tc.wantFirst {
				t.Fatalf("matched[0] = %q, want %q", matched[0], tc.wantFirst)
			}
		})
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWd) })

	for _, p := range candidates {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := retasign.WriteSignature(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chdir(candidates[0]); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{"--register"}), 0)
	testutil.AssertFileNotExists(t, jumpFile())
	testutil.AssertContains(t, testutil.ReadFile(t, registryFile()), paths.ResolveAbs(candidates[0]))

	if err := saveProjects(candidates); err != nil {
		t.Fatalf("saveProjects failed: %v", err)
	}
	testutil.FeedStdin(t, "2\n")
	testutil.AssertExitCode(t, Run([]string{"svc"}), 0)
	if got := strings.TrimSpace(testutil.ReadFile(t, jumpFile())); got != paths.ResolveAbs(candidates[1]) {
		t.Fatalf("menu choice 2 jumped to %q, want %q", got, paths.ResolveAbs(candidates[1]))
	}

	testutil.FeedStdin(t, "q\n")
	testutil.AssertExitCode(t, Run([]string{"svc"}), 0)
	testutil.AssertFileNotExists(t, jumpFile())

	unsignedA := filepath.Join(home, "unsigned-a")
	unsignedB := filepath.Join(home, "unsigned-b")
	for _, p := range []string{unsignedA, unsignedB} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveProjects([]string{unsignedA, unsignedB}); err != nil {
		t.Fatalf("saveProjects failed: %v", err)
	}
	testutil.FeedStdin(t, "y\nn\n")
	validPaths, _ := loadAndValidateCache(true)
	if len(validPaths) != 1 || validPaths[0] != paths.ResolveAbs(unsignedA) {
		t.Fatalf("expected unsignedA signed and unsignedB pruned, got %v", validPaths)
	}
	if retasign.ReadSignatureID(unsignedA) == "" {
		t.Fatal("expected .retasign written to unsignedA")
	}
}

func TestRegisterDirWriteJumpAndMenuErrors(t *testing.T) {
	home := testutil.SetupEnv(t)

	signed := filepath.Join(home, "api")
	partial := filepath.Join(home, "api-v2")
	unsigned := filepath.Join(home, "unsigned")
	skipped := filepath.Join(home, "node_modules", "pkg")
	for _, p := range []string{signed, partial, unsigned, skipped} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := retasign.WriteSignature(signed); err != nil {
		t.Fatal(err)
	}
	if _, err := retasign.WriteSignature(skipped); err != nil {
		t.Fatal(err)
	}

	RegisterDir(signed)
	RegisterDir(signed)
	RegisterDir(unsigned)
	RegisterDir(skipped)

	regContent := testutil.ReadFile(t, registryFile())
	testutil.AssertContains(t, regContent, paths.ResolveAbs(signed))
	testutil.AssertNotContains(t, regContent, "unsigned")
	testutil.AssertNotContains(t, regContent, "node_modules")

	status, matched := resolveQuery("api", []string{paths.ResolveAbs(partial), paths.ResolveAbs(signed)})
	if status != "jump" || len(matched) != 1 || matched[0] != paths.ResolveAbs(signed) {
		t.Fatalf("expected exact match to win over partial, got (%q, %v)", status, matched)
	}

	if err := writeJump(filepath.Join(home, "missing")); err == nil {
		t.Fatal("writeJump(missing) must return error")
	}
	if err := writeJump(skipped); err == nil {
		t.Fatal("writeJump(skipped) must return error")
	}

	if err := saveProjects([]string{signed, unsigned}); err != nil {
		t.Fatal(err)
	}
	testutil.FeedStdin(t, "n\n")
	if err := writeJump(unsigned); err == nil {
		t.Fatal("writeJump(unsigned) declined must return error")
	}
	testutil.AssertNotContains(t, testutil.ReadFile(t, registryFile()), "unsigned")

	partial2 := filepath.Join(home, "api-v3")
	if err := os.MkdirAll(partial2, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{partial, partial2} {
		if _, err := retasign.WriteSignature(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveProjects([]string{signed, partial, partial2}); err != nil {
		t.Fatal(err)
	}
	testutil.FeedStdin(t, "99\n")
	testutil.AssertExitCode(t, Run([]string{"api-"}), 1)

	testutil.SetupEnv(t)
	testutil.AssertExitCode(t, Run(nil), 1)
}

func TestSearchEOFKeepCollisionDisplayAndSymlinkSkip(t *testing.T) {
	home := testutil.SetupEnv(t)

	unsignedEOF := filepath.Join(home, "eof-proj")
	if err := os.MkdirAll(unsignedEOF, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := saveProjects([]string{unsignedEOF}); err != nil {
		t.Fatal(err)
	}
	testutil.FeedStdinEOF(t)
	validPaths, idMap := loadAndValidateCache(true)
	if len(validPaths) != 1 || idMap[paths.ResolveAbs(unsignedEOF)] != "rid?r" {
		t.Fatalf("expected EOF to preserve entry with rid?r, got paths=%v idMap=%v", validPaths, idMap)
	}

	projOne := filepath.Join(home, "a", "service")
	projTwo := filepath.Join(home, "b", "service")
	for _, p := range []string{projOne, projTwo} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := retasign.WriteSignature(p); err != nil {
			t.Fatal(err)
		}
	}
	resolvedOne := paths.ResolveAbs(projOne)
	resolvedTwo := paths.ResolveAbs(projTwo)
	ids := map[string]string{
		resolvedOne: retasign.ReadSignatureID(resolvedOne),
		resolvedTwo: retasign.ReadSignatureID(resolvedTwo),
	}
	listOut := testutil.CaptureStderr(t, func() {
		printProjectList([]string{resolvedOne, resolvedTwo}, ids)
	})
	testutil.AssertContains(t, listOut, "service"+ids[resolvedOne])
	testutil.AssertContains(t, listOut, "service"+ids[resolvedTwo])

	if runtime.GOOS != "windows" {
		extSigned := t.TempDir()
		if _, err := retasign.WriteSignature(extSigned); err != nil {
			t.Fatal(err)
		}
		symPath := filepath.Join(home, "linked-proj")
		if err := os.Symlink(extSigned, symPath); err == nil {
			found := scanHomeForProjects(home, 2)
			if _, ok := found[paths.ResolveAbs(symPath)]; ok {
				t.Fatal("scanHomeForProjects must skip symlinked directories")
			}
		}
	}
}
