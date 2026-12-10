package exporter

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

func matchGlobTest(t *testing.T, pattern, text string) bool {
	t.Helper()
	re, err := compileGlob(pattern)
	if err != nil {
		t.Fatalf("compileGlob(%q) failed: %v", pattern, err)
	}
	return re.MatchString(text)
}

func TestParseSizeAndCompileGlob(t *testing.T) {
	sizeCases := []struct {
		in   string
		want int64
	}{
		{"100", 100},
		{"2K", 2048},
		{"1.5M", 1572864},
		{"1G", 1073741824},
	}
	for _, tc := range sizeCases {
		t.Run("parseSize/"+tc.in, func(t *testing.T) {
			got, err := parseSize(tc.in)
			if err != nil || got != tc.want {
				t.Fatalf("parseSize(%q) = (%d, %v), want %d", tc.in, got, err, tc.want)
			}
		})
	}

	fnCases := []struct {
		name    string
		pattern string
		text    string
		want    bool
	}{
		{"exact_dir_glob", "src/*.go", "src/main.go", true},
		{"cross_slash", "*.md", "docs/readme.md", true},
		{"char_class_match", "file[0-9].txt", "file3.txt", true},
		{"char_class_miss", "file[0-9].txt", "filea.txt", false},
		{"neg_class_match", "file[!0-9].txt", "filea.txt", true},
		{"neg_class_miss", "file[!0-9].txt", "file3.txt", false},
	}
	for _, tc := range fnCases {
		t.Run("compileGlob/"+tc.name, func(t *testing.T) {
			if got := matchGlobTest(t, tc.pattern, tc.text); got != tc.want {
				t.Fatalf("compileGlob(%q).MatchString(%q) = %v, want %v", tc.pattern, tc.text, got, tc.want)
			}
		})
	}
}

func TestResolveOutputAndDangerousPaths(t *testing.T) {
	home := testutil.SetTempHome(t)

	if !isDangerousPath(home) {
		t.Fatal("home directory must be treated as dangerous")
	}
	if runtime.GOOS == "windows" {
		if !isDangerousPath(strings.ToLower(home)) {
			t.Fatal("Windows dangerous path check must be case-insensitive")
		}
		if !isDangerousPath(`C:\`) {
			t.Fatal(`C:\ must be dangerous on Windows`)
		}
	} else {
		if !isDangerousPath("/") {
			t.Fatal("/ must be dangerous")
		}
		if runtime.GOOS == "darwin" && !isDangerousPath("/Users") {
			t.Fatal("/Users must be dangerous on macOS")
		}
	}

	proj := filepath.Join(home, "proj")
	tildeOut := resolveOutputFromDir(proj, "~/out")
	want := paths.ResolveAbs(filepath.Join(home, "out", "project_export.md"))
	if tildeOut != want {
		t.Fatalf("resolveOutputFromDir(~/out) = %q, want %q", tildeOut, want)
	}
}

func TestDecodeTextLatin1Fallback(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"valid_utf8", []byte("hello \xc3\xa7"), "hello ç"},
		{"latin1_fallback", []byte{0x63, 0xe7, 0x61}, "cça"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeText(tc.in); got != tc.want {
				t.Fatalf("decodeText() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunExportFilteringAndExportignore(t *testing.T) {
	testutil.SilenceStdio(t)
	root := t.TempDir()

	testutil.WriteFile(t, filepath.Join(root, ".exportignore"), "# ignore\r\nsrc/ignored.py\r\n")
	testutil.WriteFile(t, filepath.Join(root, "src", "main.py"), "print('ok')\n")
	testutil.WriteFile(t, filepath.Join(root, "src", "ignored.py"), "print('no')\n")
	testutil.WriteFile(t, filepath.Join(root, "data", "big.csv"), "a,b\n1,2\n")
	testutil.WriteFile(t, filepath.Join(root, "node_modules", "pkg", "index.js"), "x\n")
	testutil.WriteFile(t, filepath.Join(root, ".env"), "SECRET=123\n")

	testutil.AssertExitCode(t, Run([]string{"-r", root}), 1)
	if _, err := retasign.WriteSignature(root); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(root, "exports", "project_export.md")
	testutil.AssertExitCode(t, Run([]string{"-r", root, "--include", `src\*.py`}), 0)

	content := testutil.ReadFile(t, outPath)
	testutil.AssertContains(t, content, "print('ok')")
	testutil.AssertNotContains(t, content, "print('no')")
	testutil.AssertNotContains(t, content, "SECRET=123")
	testutil.AssertNotContains(t, content, "node_modules")
	testutil.AssertContains(t, content, "## `data/`")
}

func TestExportIgnoreDetailedAndHiddenSections(t *testing.T) {
	testutil.SilenceStdio(t)

	parseCases := []struct {
		name         string
		raw          string
		wantDetailed []string
		wantHidden   []string
		wantInclude  []string
	}{
		{
			name:         "no_headings_defaults_to_detailed",
			raw:          "# custom ignore\r\nfoo.py\r\nlogs/\r\n",
			wantDetailed: []string{"foo.py", "logs/"},
		},
		{
			name:         "all_sections_with_comments",
			raw:          "#DETAILED\n# comment\na.py\ndocs/\n# HIDDEN (omit completely)\n.env\nsecret.py\n# INCLUDE\n*.godot\nassets/\n",
			wantDetailed: []string{"a.py", "docs/"},
			wantHidden:   []string{".env", "secret.py"},
			wantInclude:  []string{"*.godot", "assets/"},
		},
		{
			name:         "hidden_then_detailed_override",
			raw:          "# HIDDEN\nhid.py\n# DETAILED\ndet.py\n",
			wantDetailed: []string{"det.py"},
			wantHidden:   []string{"hid.py"},
		},
		{
			name:         "comment_starting_with_word_detailed_is_ignored",
			raw:          "# detailed note about ignores\nx.py\n",
			wantDetailed: []string{"x.py"},
		},
	}
	for _, tc := range parseCases {
		t.Run("parse/"+tc.name, func(t *testing.T) {
			got := parseExportIgnore(tc.raw)
			if strings.Join(got.Detailed, ",") != strings.Join(tc.wantDetailed, ",") ||
				strings.Join(got.Hidden, ",") != strings.Join(tc.wantHidden, ",") ||
				strings.Join(got.Include, ",") != strings.Join(tc.wantInclude, ",") {
				t.Fatalf("parseExportIgnore() = %+v, want detailed=%v hidden=%v include=%v", got, tc.wantDetailed, tc.wantHidden, tc.wantInclude)
			}
		})
	}

	root := t.TempDir()
	if _, err := retasign.WriteSignature(root); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(root, "app.py"), "print('app')\n")
	testutil.WriteFile(t, filepath.Join(root, "detailed_file.py"), "print('detailed-secret')\n")
	testutil.WriteFile(t, filepath.Join(root, "hidden_file.py"), "print('hidden-secret')\n")
	testutil.WriteFile(t, filepath.Join(root, "detailed_dir", "item.py"), "print('dir-item')\n")
	testutil.WriteFile(t, filepath.Join(root, ".env"), "SECRET=abc\n")
	testutil.WriteFile(t, filepath.Join(root, "logs", "app.log"), "log-line\n")
	testutil.WriteFile(t, filepath.Join(root, "project.godot"), "[application]\nconfig/name=\"Demo\"\n")
	testutil.WriteFile(t, filepath.Join(root, ".custom", "meta.dat"), "custom-meta\n")
	testutil.WriteFile(t, filepath.Join(root, "assets", "level.tscn"), "[gd_scene format=3]\n")
	testutil.WriteFile(t, filepath.Join(root, "assets", "bin.tscn"), string([]byte{0, 1, 2}))
	testutil.WriteFile(t, filepath.Join(root, ".exportignore"), strings.Join([]string{
		"# DETAILED",
		"detailed_file.py",
		"detailed_dir/",
		"# HIDDEN",
		"hidden_file.py",
		".env",
		"logs/",
		"# INCLUDE",
		"*.godot",
		".custom/",
		"assets/*.tscn",
	}, "\n")+"\n")

	outPath := filepath.Join(root, "exports", "project_export.md")
	testutil.AssertExitCode(t, Run([]string{"-r", root}), 0)
	out := testutil.ReadFile(t, outPath)

	testutil.AssertContains(t, out, "print('app')")
	testutil.AssertContains(t, out, "## `.exportignore`\n")
	testutil.AssertContains(t, out, "```bash\n# DETAILED\n")
	testutil.AssertContains(t, out, "`detailed_file.py`")
	testutil.AssertContains(t, out, "## `detailed_file.py`")
	testutil.AssertNotContains(t, out, "detailed-secret")
	testutil.AssertContains(t, out, "`detailed_dir/`")
	testutil.AssertContains(t, out, "## `detailed_dir/`")
	testutil.AssertNotContains(t, out, "dir-item")
	testutil.AssertContains(t, out, "config/name=\"Demo\"")
	testutil.AssertContains(t, out, "custom-meta")
	testutil.AssertContains(t, out, "[gd_scene format=3]")
	testutil.AssertContains(t, out, "## `assets/bin.tscn`\n")
	testutil.AssertContains(t, out, "_(Content was not included by reta export)_")

	for _, banned := range []string{"hidden-secret", "SECRET=abc", "log-line", "`hidden_file.py`", "`.env`", "`logs/`"} {
		testutil.AssertNotContains(t, out, banned)
	}
}

func TestEnsureExportIgnoreSectionsAndCodeFlag(t *testing.T) {
	testutil.SilenceStdio(t)

	ensureCases := []struct {
		name        string
		in          string
		wantChanged bool
		check       func(t *testing.T, out string)
	}{
		{
			name:        "empty",
			in:          "",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				if !strings.HasPrefix(out, "# DETAILED") || !strings.Contains(out, "# HIDDEN") || !strings.Contains(out, "# INCLUDE") {
					t.Fatalf("unexpected output:\n%s", out)
				}
			},
		},
		{
			name:        "missing_all_prepends_detailed_appends_hidden_include",
			in:          "foo.log\r\n",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				iDet := strings.Index(out, "# DETAILED")
				iRule := strings.Index(out, "foo.log")
				iHid := strings.Index(out, "# HIDDEN")
				iInc := strings.Index(out, "# INCLUDE")
				if !(iDet == 0 && iDet < iRule && iRule < iHid && iHid < iInc) {
					t.Fatalf("expected DETAILED < foo.log < HIDDEN < INCLUDE, got:\n%s", out)
				}
			},
		},
		{
			name:        "missing_only_detailed_prepends_detailed",
			in:          "# HIDDEN\n.env\n# INCLUDE\n*.godot\n",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				if !strings.HasPrefix(out, "# DETAILED") || strings.Index(out, "# DETAILED") > strings.Index(out, "# HIDDEN") {
					t.Fatalf("expected DETAILED at top before HIDDEN:\n%s", out)
				}
			},
		},
		{
			name:        "missing_only_include_appends_include",
			in:          "# DETAILED\nfoo.log\n# HIDDEN\n.env\n",
			wantChanged: true,
			check: func(t *testing.T, out string) {
				if !strings.HasSuffix(strings.TrimSpace(out), IncludeHeading) {
					t.Fatalf("expected INCLUDE at end:\n%s", out)
				}
			},
		},
		{
			name:        "all_present_noop",
			in:          "#DETAILED\nfoo.log\n# HIDDEN\n.env\n# INCLUDE\n*.godot\n",
			wantChanged: false,
		},
	}

	for _, tc := range ensureCases {
		t.Run("ensure/"+tc.name, func(t *testing.T) {
			out, changed := EnsureExportIgnoreSections(tc.in)
			if changed != tc.wantChanged {
				t.Fatalf("changed = %v, want %v", changed, tc.wantChanged)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}

	proj := t.TempDir()
	if _, err := retasign.WriteSignature(proj); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(proj, "main.go"), "package main\n")
	testutil.WriteFile(t, filepath.Join(proj, "main_test.go"), "package main\n")
	testutil.WriteFile(t, filepath.Join(proj, "test.go"), "package main\nfunc helper() {}\n")
	testutil.WriteFile(t, filepath.Join(proj, "lib", "test.sh"), "#!/usr/bin/env bash\necho lib\n")
	testutil.WriteFile(t, filepath.Join(proj, "tests", "run.sh"), "#!/usr/bin/env bash\necho suite\n")
	testutil.WriteFile(t, filepath.Join(proj, "internal", "testutil", "helper.go"), "package testutil\n")
	testutil.WriteFile(t, filepath.Join(proj, "src", "app.test.ts"), "test('x', () => {})\n")
	testutil.WriteFile(t, filepath.Join(proj, "src", "api.spec.js"), "describe('x', () => {})\n")
	testutil.WriteFile(t, filepath.Join(proj, "py", "test_app.py"), "def test_ok(): pass\n")
	testutil.WriteFile(t, filepath.Join(proj, "README.md"), "# Project Docs\n")
	testutil.WriteFile(t, filepath.Join(proj, "AGENTS.md"), "# Agent Rules\n")
	testutil.WriteFile(t, filepath.Join(proj, "CLAUDE.md"), "# Claude Rules\n")
	testutil.WriteFile(t, filepath.Join(proj, "docs", "guide.md"), "# Guide\n")
	testutil.WriteFile(t, filepath.Join(proj, "templates", "README.md"), "# Template Docs\n")
	testutil.WriteFile(t, filepath.Join(proj, "templates", ".exportignore"), "# DETAILED\n")
	testutil.WriteFile(t, filepath.Join(proj, "templates", "Makefile"), "all:\n\t@echo ok\n")

	outPath := filepath.Join(proj, "exports", "project_export.md")
	testutil.AssertExitCode(t, Run([]string{"-r", proj, "--code"}), 0)
	codeOut := testutil.ReadFile(t, outPath)

	for _, kept := range []string{"main.go", "test.go", "lib/test.sh", "AGENTS.md", "CLAUDE.md", "templates/README.md", "templates/.exportignore", "templates/Makefile"} {
		testutil.AssertContains(t, codeOut, kept)
	}
	for _, omitted := range []string{"main_test.go", "tests/run.sh", "testutil", "app.test.ts", "api.spec.js", "test_app.py", "- `README.md`", "## `README.md`", "docs/guide.md"} {
		testutil.AssertNotContains(t, codeOut, omitted)
	}
}

func TestEstimateTokensCodeAndProse(t *testing.T) {
	numEst := estimateTokens("123456")
	if numEst.ChatGPT != 2 || numEst.Gemini != 6 || numEst.Claude != 6 {
		t.Fatalf("unexpected digit token counts for 123456: %+v", numEst)
	}

	trEst := estimateTokens("Merhaba dünya! 2026")
	if trEst.ChatGPT < 5 || trEst.ChatGPT > 8 || trEst.Gemini < 7 || trEst.Gemini > 10 || trEst.Claude < 8 || trEst.Claude > 13 {
		t.Fatalf("unexpected Turkish+digit token counts: %+v", trEst)
	}

	emojiEst := estimateTokens("👨‍👩‍👧‍👦")
	if emojiEst.ChatGPT > 6 || emojiEst.Claude > 6 {
		t.Fatalf("ZWJ emoji inflated token estimate: %+v", emojiEst)
	}

	jsonEst := estimateTokens(`{"id":123456,"user_name":"eray_dev","active":true}`)
	if jsonEst.Claude <= jsonEst.ChatGPT {
		t.Fatalf("expected Claude 4.7+ > ChatGPT on compact JSON: %+v", jsonEst)
	}

	code := "func get_user_by_id_from_db(userId int, isActiveSession bool) (string, error) {\n\tif userId <= 0 || !isActiveSession {\n\t\treturn \"\", nil\n\t}\n\treturn \"ok\", nil\n}\n"
	est := estimateTokens(code)
	if est.ChatGPT <= 0 || est.Gemini <= est.ChatGPT || est.Claude <= est.Gemini {
		t.Fatalf("unexpected model token counts for code: %+v", est)
	}

	var sink tokenEstimate
	allocs := testing.AllocsPerRun(100, func() {
		sink = estimateTokens(code)
	})
	if allocs != 0 || sink.ChatGPT == 0 {
		t.Fatalf("expected 0 allocations, got %.0f", allocs)
	}

	prose := "The quick brown fox jumps over the lazy dog."
	pEst := estimateTokens(prose)
	if pEst.ChatGPT < 8 || pEst.ChatGPT > 14 || pEst.Claude < 8 || pEst.Claude > 15 {
		t.Fatalf("unexpected prose token estimate: %+v", pEst)
	}
}

func TestExportCLIFlagsFenceEscapingAndCleanExports(t *testing.T) {
	testutil.SilenceStdio(t)
	home := testutil.SetTempHome(t)

	emptyDir := t.TempDir()
	if _, err := retasign.WriteSignature(emptyDir); err != nil {
		t.Fatal(err)
	}

	cliCases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"unexpected_pos", []string{"unexpected"}, 2},
		{"bad_warn_mb", []string{"--warn-mb", "not-a-number"}, 2},
		{"bad_max_size", []string{"--max-size", "badsize"}, 2},
		{"dangerous_home_root", []string{"-r", home}, 1},
		{"missing_root", []string{"-r", filepath.Join(home, "nonexistent")}, 1},
		{"empty_project", []string{"-r", emptyDir}, 1},
	}
	for _, tc := range cliCases {
		t.Run("CLI/"+tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	proj := t.TempDir()
	if _, err := retasign.WriteSignature(proj); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(proj, "README.md"), "# Doc\n```go\nfmt.Println()\n```\n")
	runPath := testutil.WriteFile(t, filepath.Join(proj, "run"), "#!/usr/bin/env bash\necho ok\n")
	if err := os.Chmod(runPath, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(proj, "big.py"), strings.Repeat("x", 128))
	customOut := testutil.WriteFile(t, filepath.Join(proj, "custom", "out.md"), "STALE_EXPORT")

	testutil.AssertExitCode(t, Run([]string{"-r", proj, "-o", customOut, "--clean", "--max-size", "80"}), 0)
	outText := testutil.ReadFile(t, customOut)
	testutil.AssertNotContains(t, outText, "STALE_EXPORT")
	testutil.AssertContains(t, outText, "````markdown")
	testutil.AssertContains(t, outText, "## `run`")
	testutil.AssertContains(t, outText, "`big.py`")
	testutil.AssertContains(t, outText, "content omitted")

	testutil.AssertExitCode(t, Run([]string{"-r", proj, "--clean-exports"}), 0)
	testutil.AssertExitCode(t, Run([]string{"-r", proj, "--dir", "custom", "--clean-exports"}), 1)

	exportsDir := filepath.Join(proj, "exports")
	if err := os.MkdirAll(filepath.Join(exportsDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	expFile := testutil.WriteFile(t, filepath.Join(exportsDir, "project_export.md"), "data")

	testutil.FeedStdin(t, "n\n")
	testutil.AssertExitCode(t, Run([]string{"-r", proj, "--clean-exports"}), 0)
	testutil.AssertFileExists(t, expFile)

	testutil.FeedStdin(t, "y\n")
	testutil.AssertExitCode(t, Run([]string{"-r", proj, "--clean-exports"}), 0)
	testutil.AssertFileNotExists(t, expFile)
	testutil.AssertFileExists(t, exportsDir)

	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		upperRoot := filepath.Join(t.TempDir(), "Exports")
		if err := os.MkdirAll(upperRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := retasign.WriteSignature(upperRoot); err != nil {
			t.Fatal(err)
		}
		if cleanErr := cleanExportsDir(upperRoot, filepath.Join(upperRoot, "exports")); cleanErr == nil {
			t.Fatal("expected cleanExportsDir to refuse root named Exports")
		}
	}
}

func TestExporterEdgeCases(t *testing.T) {
	testutil.SilenceStdio(t)

	if !matchGlobTest(t, "file[0.txt", "file[0.txt") || matchGlobTest(t, "file[0.txt", "file0.txt") {
		t.Fatal("unclosed bracket in compileGlob should match literal '['")
	}

	if est := estimateTokens(""); est != (tokenEstimate{}) {
		t.Fatalf("estimateTokens(\"\") = %+v, want zero", est)
	}
	for _, sample := range []string{"日本語テスト", "Привет мир", "__init__", "a    b\n\n\nc"} {
		est := estimateTokens(sample)
		if est.ChatGPT <= 0 || est.Gemini <= 0 || est.Claude <= 0 {
			t.Fatalf("estimateTokens(%q) returned non-positive counts: %+v", sample, est)
		}
	}

	if runtime.GOOS != "windows" && !isDangerousPath("/etc") {
		t.Fatal("/etc must be dangerous on Unix")
	}

	proj := t.TempDir()
	if _, err := retasign.WriteSignature(proj); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(proj, ".github", "workflows", "ci.yml"), "name: CI\n")
	testutil.WriteFile(t, filepath.Join(proj, ".hidden", "secret.py"), "x = 1\n")
	testutil.WriteFile(t, filepath.Join(proj, "xbuild", "artifact.txt"), "stale build\n")

	err, runOut := testutil.CaptureStdoutErr(t, func() error {
		return Run([]string{"-r", proj, "--warn-mb", "0.000001"})
	})
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, runOut, "exceeds")

	exported := testutil.ReadFile(t, filepath.Join(proj, "exports", "project_export.md"))
	testutil.AssertContains(t, exported, ".github/workflows/ci.yml")
	testutil.AssertNotContains(t, exported, ".hidden")
	testutil.AssertNotContains(t, exported, "xbuild")

	emptySub := filepath.Join(proj, "exports", "empty-sub")
	if mkErr := os.MkdirAll(emptySub, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if rmErr := os.Remove(filepath.Join(proj, "exports", "project_export.md")); rmErr != nil {
		t.Fatal(rmErr)
	}
	testutil.FeedStdin(t, "y\n")
	cleanOut := testutil.CaptureStdout(t, func() {
		if cleanErr := cleanExportsDir(proj, filepath.Join(proj, "exports")); cleanErr != nil {
			t.Fatalf("cleanExportsDir(empty-sub) failed: %v", cleanErr)
		}
	})
	testutil.AssertContains(t, cleanOut, "empty folder(s)")
	testutil.AssertFileNotExists(t, emptySub)
}

func TestCompileAndMatchesCompiledIgnore(t *testing.T) {
	rules := compileIgnorePatterns([]string{"src/generated", "keepfile/", "tests/", "*.log", "[unclosed"})

	cases := []struct {
		name  string
		path  string
		isDir bool
		want  bool
	}{
		{"dir_without_slash", "src/generated", true, true},
		{"trailing_slash_skips_file", "keepfile", false, false},
		{"trailing_slash_matches_dir", "keepfile", true, true},
		{"nested_dir_trailing_slash", "pkg/tests", true, true},
		{"nested_child_under_dir_rule", "keepfile/sub", true, true},
		{"glob_basename", "var/app.log", false, true},
		{"unmatched_source_file", "src/main.go", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesCompiledIgnore(tc.path, tc.isDir, rules); got != tc.want {
				t.Fatalf("matchesCompiledIgnore(%q, %v) = %v, want %v", tc.path, tc.isDir, got, tc.want)
			}
		})
	}
}

func TestExtensionlessEmptyFileExclusionsAndDirDotCleanExports(t *testing.T) {
	testutil.SilenceStdio(t)

	proj := t.TempDir()
	if _, err := retasign.WriteSignature(proj); err != nil {
		t.Fatal(err)
	}

	testutil.WriteFile(t, filepath.Join(proj, "empty.txt"), "   \n")
	testutil.WriteFile(t, filepath.Join(proj, "plainbin"), "no shebang here\n")
	testutil.WriteFile(t, filepath.Join(proj, "package-lock.json"), "{}\n")
	testutil.WriteFile(t, filepath.Join(proj, "logo.png"), "pngdata")

	testutil.AssertExitCode(t, Run([]string{"-r", proj, "--dir", ".", "--clean-exports"}), 1)
	testutil.AssertExitCode(t, Run([]string{"-r", proj}), 0)

	exported := testutil.ReadFile(t, filepath.Join(proj, "exports", "project_export.md"))
	testutil.AssertContains(t, exported, "_(empty file)_")
	testutil.AssertContains(t, exported, "`package-lock.json`")
	testutil.AssertContains(t, exported, "`logo.png`")
	testutil.AssertContains(t, exported, "content omitted")
	testutil.AssertNotContains(t, exported, "plainbin")
}

func TestFormattingSizeErrorsAndSymlinkSkipping(t *testing.T) {
	testutil.SilenceStdio(t)

	if got, err := parseSize(""); err != nil || got != 0 {
		t.Fatalf("parseSize(\"\") = (%d, %v), want (0, nil)", got, err)
	}
	for _, bad := range []string{"-1M", "-5", "nanM", "infG", "9999999999999G"} {
		if _, err := parseSize(bad); err == nil {
			t.Fatalf("expected parseSize(%q) to fail", bad)
		}
	}

	commaCases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{1234567, "1,234,567"},
	}
	for _, tc := range commaCases {
		if got := formatCommas(tc.in); got != tc.want {
			t.Fatalf("formatCommas(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := humanSize(1024 * 1024 * 1024 * 1024); got != "1.0 TB" {
		t.Fatalf("humanSize(1TB) = %q, want 1.0 TB", got)
	}

	if runtime.GOOS != "windows" {
		proj := t.TempDir()
		if _, err := retasign.WriteSignature(proj); err != nil {
			t.Fatal(err)
		}
		realFile := testutil.WriteFile(t, filepath.Join(proj, "real.go"), "package main\n")
		extFile := testutil.WriteFile(t, filepath.Join(t.TempDir(), "ext.go"), "package ext\n")
		if err := os.Symlink(extFile, filepath.Join(proj, "link.go")); err != nil {
			t.Skipf("symlink creation not permitted: %v", err)
		}
		expSub := filepath.Join(proj, "exports")
		testutil.WriteFile(t, filepath.Join(expSub, "a.md"), "1234")
		_ = os.Symlink(extFile, filepath.Join(expSub, "linked.md"))

		sigSize := len(testutil.ReadFile(t, filepath.Join(proj, retasign.SignFilename)))
		wantTotal := int64(len("package main\n") + 4 + sigSize)
		if sz := dirTotalSize(proj); sz != wantTotal {
			t.Fatalf("dirTotalSize() = %d, want %d (symlinks must be excluded)", sz, wantTotal)
		}
		cnt, expBytes := dirFileStats(expSub)
		if cnt != 1 || expBytes != 4 {
			t.Fatalf("dirFileStats() = (%d, %d), want (1, 4)", cnt, expBytes)
		}

		files, _, _ := scanProject(scanConfig{root: proj})
		if len(files) != 1 || files[0] != realFile {
			t.Fatalf("scanProject() = %v, want [%s]", files, realFile)
		}
	}
}
