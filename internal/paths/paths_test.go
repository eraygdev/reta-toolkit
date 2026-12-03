package paths

import (
	"path/filepath"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestAppPaths(t *testing.T) {
	home := testutil.SetTempHome(t)

	cases := []struct {
		name string
		fn   func() (string, error)
		want string
	}{
		{"RetaRoot", RetaRoot, filepath.Join(home, ".reta")},
		{"ConfigFile", ConfigFile, filepath.Join(home, ".config", "reta", "config")},
		{"PromptsFile", PromptsFile, filepath.Join(home, ".config", "reta", "prompts.json")},
		{"ProjectsFile", ProjectsFile, filepath.Join(home, ".config", "reta", "projects.txt")},
		{"JumpFile", JumpFile, filepath.Join(home, ".cache", "reta", "last_path")},
		{"WatchStateFile", WatchStateFile, filepath.Join(home, ".cache", "reta", "watch.json")},
		{"WatchLogFile", WatchLogFile, filepath.Join(home, ".cache", "reta", "watch.log")},
		{"TerminalsDir", TerminalsDir, filepath.Join(home, ".cache", "reta", "terminals")},
		{"LocalBinFile", LocalBinFile, filepath.Join(home, ".local", "bin", "reta")},
		{"BashCompletionFile", BashCompletionFile, filepath.Join(home, ".local", "share", "bash-completion", "completions", "reta")},
		{"ZshCompletionFile", ZshCompletionFile, filepath.Join(home, ".zfunc", "_reta")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn()
			if err != nil || got != tc.want {
				t.Fatalf("%s() = (%q, %v), want (%q, nil)", tc.name, got, err, tc.want)
			}
		})
	}
}

func TestExpandTildeDisplayPathAndResolveAbs(t *testing.T) {
	home := testutil.SetTempHome(t)

	expandCases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"~", home},
		{"~/docs/a.md", filepath.Join(home, "docs", "a.md")},
		{`~\docs\a.md`, filepath.Join(home, "docs", "a.md")},
		{"  ~/a/../b  ", filepath.Join(home, "b")},
		{"~other/file", filepath.Clean("~other/file")},
	}
	for _, tc := range expandCases {
		t.Run("ExpandTilde/"+tc.in, func(t *testing.T) {
			if got := ExpandTilde(tc.in); got != tc.want {
				t.Fatalf("ExpandTilde(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	sub := filepath.Join(home, "work", "app")
	displayCases := []struct {
		name string
		in   string
		want string
	}{
		{"home_root", home, "~"},
		{"sub_dir", sub, "~/work/app"},
	}
	for _, tc := range displayCases {
		t.Run("DisplayPath/"+tc.name, func(t *testing.T) {
			if got := DisplayPath(tc.in); got != tc.want {
				t.Fatalf("DisplayPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	if resolved := ResolveAbs(sub); !filepath.IsAbs(resolved) {
		t.Fatalf("ResolveAbs(%q) = %q, expected absolute path", sub, resolved)
	}

	outside := filepath.Join(t.TempDir(), "outside")
	if got := DisplayPath(outside); got != outside {
		t.Fatalf("DisplayPath(%q) = %q, want %q", outside, got, outside)
	}

	sibling := home + "-other"
	if got := DisplayPath(sibling); got != sibling {
		t.Fatalf("DisplayPath(%q) = %q, want %q", sibling, got, sibling)
	}

	if got := WindowsBinDir(); got != filepath.Join(home, "AppData", "Local", "reta", "bin") {
		t.Fatalf("WindowsBinDir() = %q", got)
	}

	root := filepath.Join(t.TempDir(), ".reta")
	for _, tc := range []struct {
		parent     string
		child      string
		allowEqual bool
		want       bool
	}{
		{root, root, true, true},
		{root, root, false, false},
		{root, filepath.Join(root, "bin", "reta"), false, true},
		{root, root + "-other", true, false},
		{root, filepath.Dir(root), true, false},
		{"", root, true, false},
		{root, "", true, false},
	} {
		if got := IsWithinDir(tc.parent, tc.child, tc.allowEqual); got != tc.want {
			t.Fatalf("IsWithinDir(%q, %q, %v) = %v, want %v", tc.parent, tc.child, tc.allowEqual, got, tc.want)
		}
	}

	ancRoot := ResolveAbs(t.TempDir())
	ancTarget := filepath.Join(ancRoot, "missing-dir", "file.go")
	gotAnc, err := ResolveExistingAncestor(ancTarget)
	if err != nil || gotAnc != ancTarget {
		t.Fatalf("ResolveExistingAncestor() = (%q, %v), want (%q, nil)", gotAnc, err, ancTarget)
	}
}
