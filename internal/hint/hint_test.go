package hint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestPrintTargetNextSteps(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "on")

	dir := t.TempDir()
	mkPath := filepath.Join(dir, "Makefile")

	content := strings.Join([]string{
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
		"test:",
		"\t@echo test",
	}, "\n")

	if err := os.WriteFile(mkPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := PrintTargetNextSteps(mkPath, "build"); err != nil {
		t.Fatalf("PrintTargetNextSteps(build) returned unexpected error: %v", err)
	}

	if err := PrintTargetNextSteps(mkPath, "deploy"); err != nil {
		t.Fatalf("PrintTargetNextSteps(deploy) returned unexpected error: %v", err)
	}

	if err := PrintTargetNextSteps(mkPath, "test"); err != nil {
		t.Fatalf("PrintTargetNextSteps(test) returned unexpected error: %v", err)
	}

	if err := PrintTargetNextSteps(mkPath, "nonexistent"); err != nil {
		t.Fatalf("PrintTargetNextSteps(nonexistent) returned unexpected error: %v", err)
	}

	if err := PrintTargetNextSteps(filepath.Join(dir, "missing_makefile"), "build"); err != nil {
		t.Fatalf("PrintTargetNextSteps with missing file should return nil, got: %v", err)
	}
}

func TestPrintTargetNextStepsDisabled(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("RETA_HINTS", "off")

	dir := t.TempDir()
	mkPath := filepath.Join(dir, "Makefile")
	if err := os.WriteFile(mkPath, []byte("# Next 1: step\nbuild:\n\t@echo ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := PrintTargetNextSteps(mkPath, "build"); err != nil {
		t.Fatalf("expected nil when hints disabled, got: %v", err)
	}
}

func TestRunHelper(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "off")

	if err := Run([]string{"--help"}); err != nil {
		t.Fatalf("Run(--help) failed: %v", err)
	}
	if err := Run([]string{"-h"}); err != nil {
		t.Fatalf("Run(-h) failed: %v", err)
	}
	if err := Run(nil); err != nil {
		t.Fatalf("Run(nil) failed: %v", err)
	}
}
