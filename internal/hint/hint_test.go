package hint

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestPrintTargetNextSteps(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")

	dir := t.TempDir()
	mkPath := filepath.Join(dir, "Makefile")
	testutil.WriteFile(t, mkPath, strings.Join([]string{
		"# Next 1: make test          Run test suite",
		"\t# Next 2: git status -sb     Check modified files",
		"build:",
		"\t@echo build",
		"",
		"# Comment line",
		"# next: make logs-errors",
		"deploy: build",
		"\t@echo deploy",
		"",
		"# Next 1: stale hint before assignment",
		"VAR := value",
		"test:",
		"\t@echo test",
		"",
		"# Next 1: hint consumed by first",
		"first:",
		"\t@echo first",
		"second:",
		"\t@echo second",
	}, "\n"))

	cases := []struct {
		name        string
		makefile    string
		target      string
		hintsEnv    string
		wantStrings []string
		banStrings  []string
		wantEmpty   bool
	}{
		{
			name:        "build_multi_hints",
			makefile:    mkPath,
			target:      "build",
			hintsEnv:    "on",
			wantStrings: []string{"Next steps:", "make test          Run test suite", "git status -sb     Check modified files"},
		},
		{
			name:        "deploy_case_insensitive_next",
			makefile:    mkPath,
			target:      "deploy",
			hintsEnv:    "on",
			wantStrings: []string{"make logs-errors"},
			banStrings:  []string{"make test"},
		},
		{
			name:      "reset_by_assignment",
			makefile:  mkPath,
			target:    "test",
			hintsEnv:  "on",
			wantEmpty: true,
		},
		{
			name:      "cleared_after_previous_target",
			makefile:  mkPath,
			target:    "second",
			hintsEnv:  "on",
			wantEmpty: true,
		},
		{
			name:      "nonexistent_target",
			makefile:  mkPath,
			target:    "nonexistent",
			hintsEnv:  "on",
			wantEmpty: true,
		},
		{
			name:      "missing_makefile",
			makefile:  filepath.Join(dir, "missing_makefile"),
			target:    "build",
			hintsEnv:  "on",
			wantEmpty: true,
		},
		{
			name:      "hints_disabled",
			makefile:  mkPath,
			target:    "build",
			hintsEnv:  "off",
			wantEmpty: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RETA_HINTS", tc.hintsEnv)
			err, out := testutil.CaptureStdoutErr(t, func() error {
				return PrintTargetNextSteps(tc.makefile, tc.target)
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantEmpty && out != "" {
				t.Fatalf("expected empty output, got %q", out)
			}
			for _, w := range tc.wantStrings {
				testutil.AssertContains(t, out, w)
			}
			for _, b := range tc.banStrings {
				testutil.AssertNotContains(t, out, b)
			}
		})
	}
}

func TestRunHelper(t *testing.T) {
	testutil.SetupEnv(t)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"long_help", []string{"--help"}},
		{"short_help", []string{"-h"}},
		{"empty_args", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err, out := testutil.CaptureStdoutErr(t, func() error { return Run(tc.args) })
			if err != nil || out != "" {
				t.Fatalf("Run(%v) = (err=%v, out=%q), want (nil, \"\")", tc.args, err, out)
			}
		})
	}
}

func TestRunExplicitAndBaseMKFallback(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "on")

	workDir := testutil.ChdirTemp(t)
	home := testutil.SetTempHome(t)

	testutil.WriteFile(t, filepath.Join(workDir, "Makefile"), "custom:\n\t@echo ok\n")
	testutil.WriteFile(t, filepath.Join(home, ".reta", "lib", "base.mk"), "# Next 1: git status -sb\ncheck:\n\t@echo check\n")
	customMK := testutil.WriteFile(t, filepath.Join(workDir, "custom.mk"), "# Next 1: echo custom-step\nrun:\n\t@echo run\n")

	err, out := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"check"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, out, "git status -sb")

	err, explicitOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"run", customMK}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, explicitOut, "echo custom-step")
}
