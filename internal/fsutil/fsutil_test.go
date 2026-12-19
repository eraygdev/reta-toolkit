package fsutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestIsBinaryBytesAndNormalizeText(t *testing.T) {
	binCases := []struct {
		name string
		in   []byte
		want bool
	}{
		{"contains_nul", []byte{'a', 0, 'b'}, true},
		{"plain_utf8", []byte("utf-8 text\n"), false},
	}
	for _, tc := range binCases {
		t.Run("IsBinaryBytes/"+tc.name, func(t *testing.T) {
			if got := IsBinaryBytes(tc.in); got != tc.want {
				t.Fatalf("IsBinaryBytes(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}

	normCases := []struct {
		name string
		in   string
		want string
	}{
		{"bom_and_crlf", "\xef\xbb\xbfline1\r\nline2\r\n", "line1\nline2\n"},
		{"plain_lf", "line1\nline2\n", "line1\nline2\n"},
	}
	for _, tc := range normCases {
		t.Run("NormalizeText/"+tc.name, func(t *testing.T) {
			if got := NormalizeText(tc.in); got != tc.want {
				t.Fatalf("NormalizeText() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsEnvGitignored(t *testing.T) {
	cases := []struct {
		name    string
		content string
		create  bool
		want    bool
	}{
		{"missing_gitignore", "", false, false},
		{"only_dist", "dist/\n", true, false},
		{"commented_env", "# .env\n", true, false},
		{"root_slash_env", "/.env\n", true, true},
		{"globstar_env", "**/.env*\n", true, true},
		{"suffix_env", "*.env\n", true, true},
		{"env_wildcard_with_crlf", "# comment\r\n.env*\r\n", true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.create {
				testutil.WriteFile(t, filepath.Join(dir, ".gitignore"), tc.content)
			}
			if got := IsEnvGitignored(dir); got != tc.want {
				t.Fatalf("IsEnvGitignored() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseKeyValueFile(t *testing.T) {
	cfgPath := testutil.WriteFile(t, filepath.Join(t.TempDir(), "config"), "\xef\xbb\xbf# comment\r\ninvalid_line\r\nhints = off\r\nhints=on\r\nendpoint=https://a.test?x=1&y=2\r\n")
	values, err := ParseKeyValueFile(cfgPath)
	if err != nil {
		t.Fatalf("ParseKeyValueFile failed: %v", err)
	}
	if values["hints"] != "on" {
		t.Fatalf("values[hints] = %q, want %q", values["hints"], "on")
	}
	if values["endpoint"] != "https://a.test?x=1&y=2" {
		t.Fatalf("values[endpoint] = %q, want preserved '=' in value", values["endpoint"])
	}
	if _, err := ParseKeyValueFile(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestIsTestPathAndDirClassification(t *testing.T) {
	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"tests", true, true},
		{"testdata", true, true},
		{"internal/testutil", true, true},
		{"src", true, false},
		{"internal/secrets/check_secrets_test.go", false, true},
		{"src/app.test.ts", false, true},
		{"src/api.spec.js", false, true},
		{"spec/user_spec.rb", false, true},
		{"src/UserTest.java", false, true},
		{"src/UserTests.java", false, true},
		{"src/UserTest.kt", false, true},
		{"py/conftest.py", false, true},
		{"tests/run.sh", false, true},
		{"internal/testutil/testutil.go", false, true},
		{"src/main.go", false, false},
		{"lib/test.sh", false, false},
		{"app.py", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			if tc.isDir {
				if got := IsTestDir(filepath.Base(tc.path)); got != tc.want {
					t.Fatalf("IsTestDir(%q) = %v, want %v", tc.path, got, tc.want)
				}
			} else {
				if got := IsTestPath(tc.path); got != tc.want {
					t.Fatalf("IsTestPath(%q) = %v, want %v", tc.path, got, tc.want)
				}
			}
		})
	}
}

func TestOSJunkAndBinaryProbeBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{".DS_Store", true},
		{"Thumbs.db", true},
		{"desktop.ini", true},
		{"main.go", false},
	} {
		if got := IsOSJunkFile(tc.name); got != tc.want {
			t.Fatalf("IsOSJunkFile(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}

	atLimit := make([]byte, binaryProbeLimit)
	for i := range atLimit {
		atLimit[i] = 'a'
	}
	atLimit[binaryProbeLimit-1] = 0
	if !IsBinaryBytes(atLimit) {
		t.Fatal("expected NUL at binaryProbeLimit-1 to be detected")
	}

	pastLimit := make([]byte, binaryProbeLimit+1)
	for i := range pastLimit {
		pastLimit[i] = 'a'
	}
	pastLimit[binaryProbeLimit] = 0
	if IsBinaryBytes(pastLimit) {
		t.Fatal("NUL past binaryProbeLimit should not be probed")
	}
}

func TestDetectLanguageEnvHelpersAndWriteFiles(t *testing.T) {
	langCases := []struct {
		file     string
		fallback string
		def      string
		want     string
	}{
		{"cmd/app/main.go", "", "plaintext", "go"},
		{"Dockerfile", "", "", "dockerfile"},
		{"Justfile", "", "", "makefile"},
		{"docker-compose.yml", "", "", "yaml"},
		{".env.example", "", "", "bash"},
		{".exportignore", "", "", "bash"},
		{"notes.unknown", "Rust", "plaintext", "rust"},
		{"README", "", "plaintext", "plaintext"},
		{"README", "", "", ""},
	}
	for _, tc := range langCases {
		if got := DetectLanguage(tc.file, tc.fallback, tc.def); got != tc.want {
			t.Fatalf("DetectLanguage(%q, %q, %q) = %q, want %q", tc.file, tc.fallback, tc.def, got, tc.want)
		}
	}

	envCases := []struct {
		name         string
		wantTemplate bool
		wantSecret   bool
	}{
		{".env", false, true},
		{".env.local", false, true},
		{".env.production", false, true},
		{".env.example", true, false},
		{".env.sample", true, false},
		{".env.template", true, false},
		{"main.go", false, false},
	}
	for _, tc := range envCases {
		if got := IsEnvTemplateFile(tc.name); got != tc.wantTemplate {
			t.Fatalf("IsEnvTemplateFile(%q) = %v, want %v", tc.name, got, tc.wantTemplate)
		}
		if got := IsEnvSecretFile(tc.name); got != tc.wantSecret {
			t.Fatalf("IsEnvSecretFile(%q) = %v, want %v", tc.name, got, tc.wantSecret)
		}
	}

	dir := t.TempDir()
	pubPath := filepath.Join(dir, "nested", "pub.txt")
	if err := WriteFileWithDir(pubPath, []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFileWithDir failed: %v", err)
	}
	if got := testutil.ReadFile(t, pubPath); got != "hello" {
		t.Fatalf("pub.txt = %q, want hello", got)
	}

	privPath := filepath.Join(dir, "sec", "priv.txt")
	if err := WritePrivateFile(privPath, []byte("secret")); err != nil {
		t.Fatalf("WritePrivateFile failed: %v", err)
	}
	if got := testutil.ReadFile(t, privPath); got != "secret" {
		t.Fatalf("priv.txt = %q, want secret", got)
	}
}

func TestSharedPathChecksAndGitHelpers(t *testing.T) {
	if !IsExportArtifactFile("project_export.md") || !IsExportArtifactFile("project_export.txt") || IsExportArtifactFile("README.md") {
		t.Fatal("unexpected IsExportArtifactFile result")
	}
	if !IsIgnoredVCSOrBuildDir(".git") || !IsIgnoredVCSOrBuildDir("node_modules") || IsIgnoredVCSOrBuildDir("src") {
		t.Fatal("unexpected IsIgnoredVCSOrBuildDir result")
	}

	dir := t.TempDir()
	file := testutil.WriteFile(t, filepath.Join(dir, "sample.txt"), "ok")
	if !FileExists(file) || !IsRegularFile(file) || IsDir(file) {
		t.Fatalf("unexpected file status helpers for %s", file)
	}
	if !FileExists(dir) || !IsDir(dir) || IsRegularFile(dir) {
		t.Fatalf("unexpected dir status helpers for %s", dir)
	}
	missing := filepath.Join(dir, "missing")
	if FileExists(missing) || IsRegularFile(missing) || IsDir(missing) {
		t.Fatalf("expected missing path %s to return false", missing)
	}

	if IsGitRepo(dir) {
		t.Fatal("plain temp dir must not report as git repo")
	}
	testutil.InitGitRepo(t, dir)
	sub := filepath.Join(dir, "nested", "pkg")
	if err := os.MkdirAll(sub, DefaultDirPerm); err != nil {
		t.Fatal(err)
	}
	if !IsGitRepo(sub) {
		t.Fatal("nested dir inside git repo must report true")
	}
	top, ok := GitToplevel(sub)
	if !ok || top == "" {
		t.Fatalf("GitToplevel(%s) = (%q, %v)", sub, top, ok)
	}
	gitDir, ok := GitCommonDir(sub)
	if !ok || gitDir == "" {
		t.Fatalf("GitCommonDir(%s) = (%q, %v)", sub, gitDir, ok)
	}
}

func TestParseLocalGoModReplaces(t *testing.T) {
	dir := t.TempDir()
	goModPath := testutil.WriteFile(t, filepath.Join(dir, "go.mod"), strings.Join([]string{
		"module example.com/app",
		"",
		"replace (",
		"\tgithub.com/eraygdev/reta-apply => ../reta-apply // local dev",
		"\tgithub.com/eraygdev/reta-export => ../reta-export",
		"\tgithub.com/eraygdev/reta-system => ../reta-system",
		"\tgithub.com/other/remote v1.0.0 => github.com/other/fork v1.1.0",
		")",
		"",
		`replace github.com/eraygdev/quoted => "../my dir/mod"`,
	}, "\n"))

	replaces, err := ParseLocalGoModReplaces(goModPath)
	if err != nil {
		t.Fatalf("ParseLocalGoModReplaces failed: %v", err)
	}
	if len(replaces) != 4 {
		t.Fatalf("got %d local replaces, want 4: %+v", len(replaces), replaces)
	}
	want := []LocalModuleReplace{
		{ModulePath: "github.com/eraygdev/reta-apply", TargetPath: "../reta-apply"},
		{ModulePath: "github.com/eraygdev/reta-export", TargetPath: "../reta-export"},
		{ModulePath: "github.com/eraygdev/reta-system", TargetPath: "../reta-system"},
		{ModulePath: "github.com/eraygdev/quoted", TargetPath: "../my dir/mod"},
	}
	for i := range want {
		if replaces[i] != want[i] {
			t.Fatalf("replaces[%d] = %+v, want %+v", i, replaces[i], want[i])
		}
	}

	if _, err := ParseLocalGoModReplaces(filepath.Join(dir, "missing.mod")); err == nil {
		t.Fatal("expected error for missing go.mod")
	}
}
