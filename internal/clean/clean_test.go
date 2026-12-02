package clean

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestRunHelpAndUnknownOption(t *testing.T) {
	testutil.SetupEnv(t)

	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}
}

func TestCleanPythonCachesRespectsSkipDirs(t *testing.T) {
	home := t.TempDir()

	files := []struct {
		rel      string
		wantKept bool
	}{
		{filepath.Join("proj", "__pycache__", "mod.cpython-312.pyc"), false},
		{filepath.Join("proj", "old.pyc"), false},
		{filepath.Join("proj", "app.py"), true},
		{filepath.Join("proj", ".venv", "__pycache__", "keep.pyc"), true},
		{filepath.Join("proj", "node_modules", "keep.pyc"), true},
	}
	for _, f := range files {
		testutil.WriteFile(t, filepath.Join(home, f.rel), "x")
	}

	if err := cleanPythonCaches(home); err != nil {
		t.Fatalf("cleanPythonCaches failed: %v", err)
	}

	for _, f := range files {
		full := filepath.Join(home, f.rel)
		if f.wantKept {
			testutil.AssertFileExists(t, full)
		} else {
			testutil.AssertFileNotExists(t, full)
		}
	}
	testutil.AssertFileNotExists(t, filepath.Join(home, "proj", "__pycache__"))
}

func TestRemoveDirContentsKeepsParentDir(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "sub", "item.txt"), "data")
	testutil.WriteFile(t, filepath.Join(dir, "top.txt"), "data")

	if err := removeDirContents(dir); err != nil {
		t.Fatalf("removeDirContents failed: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("expected parent dir to remain: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty dir, got %d entries", len(entries))
	}
}

func TestPurgePipCacheRemovesExtraDirs(t *testing.T) {
	t.Setenv("PATH", "")

	dirA := filepath.Join(t.TempDir(), "pip-cache-a")
	dirB := filepath.Join(t.TempDir(), "pip-cache-b")
	for _, d := range []string{dirA, dirB} {
		testutil.WriteFile(t, filepath.Join(d, "wheel.whl"), "x")
	}

	if err := purgePipCache("", dirA, dirB); err != nil {
		t.Fatalf("purgePipCache failed: %v", err)
	}

	for _, d := range []string{dirA, dirB} {
		testutil.AssertFileNotExists(t, d)
	}
}

func TestCleanHelpersEdgeCases(t *testing.T) {
	for _, blank := range []string{"", "   "} {
		if err := cleanPythonCaches(blank); err == nil {
			t.Fatalf("cleanPythonCaches(%q) expected error, got nil", blank)
		}
	}

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if err := removeDirContents(missing); err != nil {
		t.Fatalf("removeDirContents(missing) = %v, want nil", err)
	}

	regularFile := testutil.WriteFile(t, filepath.Join(t.TempDir(), "file.txt"), "data")
	if err := removeDirContents(regularFile); err == nil {
		t.Fatal("removeDirContents(file) expected error, got nil")
	}

	if err := removeCachePath(regularFile); err != nil {
		t.Fatalf("removeCachePath(file) failed: %v", err)
	}
	testutil.AssertFileNotExists(t, regularFile)
	if err := removeCachePath(missing); err != nil {
		t.Fatalf("removeCachePath(missing) = %v, want nil", err)
	}
}
