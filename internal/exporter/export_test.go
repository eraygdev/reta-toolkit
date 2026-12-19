package exporter

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestExportCLIWrapperAndIntegration(t *testing.T) {
	testutil.SetupEnv(t)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"unexpected_pos", []string{"unexpected"}, 2},
		{"bad_warn_mb", []string{"--warn-mb", "nan"}, 2},
		{"bad_max_size", []string{"--max-size", "badsize"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	root := t.TempDir()
	testutil.WriteFile(t, filepath.Join(root, ".exportignore"), "# HIDDEN\nsecret.py\n# INCLUDE\n*.custom\n")
	testutil.WriteFile(t, filepath.Join(root, "app.py"), "print('ok')\n")
	testutil.WriteFile(t, filepath.Join(root, "secret.py"), "print('hidden')\n")
	testutil.WriteFile(t, filepath.Join(root, "data.custom"), "custom=1\n")
	testutil.WriteFile(t, filepath.Join(root, "app_test.py"), "def test_x(): pass\n")

	testutil.AssertExitCode(t, Run([]string{"-r", root}), 1)
	if _, err := retasign.WriteSignature(root); err != nil {
		t.Fatal(err)
	}

	testutil.AssertExitCode(t, Run([]string{"-r", root, "--code"}), 0)
	outPath := filepath.Join(root, "exports", "project_export.md")
	exported := testutil.ReadFile(t, outPath)
	testutil.AssertContains(t, exported, "print('ok')")
	testutil.AssertContains(t, exported, "custom=1")
	testutil.AssertNotContains(t, exported, "print('hidden')")
	testutil.AssertNotContains(t, exported, "app_test.py")

	testutil.FeedStdin(t, "y\n")
	testutil.AssertExitCode(t, Run([]string{"-r", root, "--clean-exports"}), 0)
	testutil.AssertFileNotExists(t, outPath)
}

func TestEnsureExportIgnoreSectionsWrapper(t *testing.T) {
	out, changed := EnsureExportIgnoreSections("logs/\n")
	if !changed {
		t.Fatal("expected EnsureExportIgnoreSections to add missing headings")
	}
	if !strings.Contains(out, "# DETAILED") || !strings.Contains(out, "# HIDDEN") || !strings.Contains(out, "# INCLUDE") {
		t.Fatalf("unexpected sections output:\n%s", out)
	}
}
