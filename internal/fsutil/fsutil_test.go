package fsutil

import (
	"path/filepath"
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
	cfgPath := testutil.WriteFile(t, filepath.Join(t.TempDir(), "config"), "\xef\xbb\xbf# comment\r\ninvalid_line\r\nhints = off\r\nhints=on\r\n")
	values, err := ParseKeyValueFile(cfgPath)
	if err != nil {
		t.Fatalf("ParseKeyValueFile failed: %v", err)
	}
	if values["hints"] != "on" {
		t.Fatalf("values[hints] = %q, want %q", values["hints"], "on")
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
