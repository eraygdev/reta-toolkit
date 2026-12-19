package apply

import (
	"path/filepath"
	"testing"

	libapply "github.com/eraygdev/reta-apply"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestApplyCLIValidationAndUndoIntegration(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	testutil.SilenceStdio(t)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"undo_and_redo", []string{"--undo", "--redo"}, 2},
		{"undo_with_file", []string{"--undo", "patch.md"}, 2},
		{"redo_with_file", []string{"--redo", "patch.md"}, 2},
		{"watch_with_undo", []string{"--watch", "--undo"}, 2},
		{"watch_multiple", []string{"--watch", "--watch-stop"}, 2},
		{"watch_disabled", []string{"--watch"}, 1},
		{"watch_status", []string{"--watch-status"}, 0},
		{"watch_stop_idle", []string{"--watch-stop"}, 0},
		{"watch_ensure_disabled", []string{"--watch-ensure"}, 0},
		{"stdin_with_file", []string{"--stdin", "patch.md"}, 2},
		{"unsigned_project", []string{"--undo"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{"--undo"}), 1)
	testutil.AssertExitCode(t, Run([]string{"--redo"}), 1)

	root := paths.ResolveAbs(dir)
	target := testutil.WriteFile(t, filepath.Join(root, "x.txt"), "before\n")
	deps := buildDeps()
	req := libapply.ApplyRequest{
		Root: root,
		RawOps: []libapply.ParsedOp{{
			Index:    1,
			FilePath: "x.txt",
			Kind:     libapply.OpReplace,
			Find:     "before",
			Replace:  "after",
		}},
		SelectedIDs: map[string]int{"op-1": 0},
		Scope:       libapply.ScopeWeb,
		Deps:        deps,
	}
	if _, err := libapply.ApplySelectedWithScope(req); err != nil {
		t.Fatal(err)
	}

	testutil.AssertExitCode(t, Run([]string{"--undo"}), 0)
	if got := testutil.ReadFile(t, target); got != "before\n" {
		t.Fatalf("after undo = %q, want before\\n", got)
	}

	testutil.AssertExitCode(t, Run([]string{"--redo"}), 0)
	if got := testutil.ReadFile(t, target); got != "after\n" {
		t.Fatalf("after redo = %q, want after\\n", got)
	}
}

func TestReadApplyMarkdownAndWatchStatusOutput(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	testutil.SilenceStdio(t)

	testutil.FeedStdin(t, "## Stdin Patch\n")
	stdinContent, err := readApplyMarkdown(true, nil)
	if err != nil || stdinContent != "## Stdin Patch\n" {
		t.Fatalf("readApplyMarkdown(stdin) = (%q, %v)", stdinContent, err)
	}

	patchFile := testutil.WriteFile(t, filepath.Join(dir, "patch.md"), "## File Patch\n")
	fileContent, err := readApplyMarkdown(false, []string{patchFile})
	if err != nil || fileContent != "## File Patch\n" {
		t.Fatalf("readApplyMarkdown(file) = (%q, %v)", fileContent, err)
	}

	_, missingErr := readApplyMarkdown(false, []string{filepath.Join(dir, "missing.md")})
	testutil.AssertExitCode(t, missingErr, 1)

	_, extraErr := readApplyMarkdown(false, []string{"a.md", "b.md"})
	testutil.AssertExitCode(t, extraErr, 2)

	testutil.AssertExitCode(t, Run([]string{"--watch-fg"}), 1)

	stoppedOut := testutil.CaptureStdout(t, PrintWatchStatus)
	testutil.AssertContains(t, stoppedOut, "stopped (config hud=off, monitor=0)")

	testutil.AssertExitCode(t, config.Run([]string{"hud", "on"}), 0)
	testutil.AssertExitCode(t, config.Run([]string{"--", "hud-monitor", "-1"}), 0)
	enabledOut := testutil.CaptureStdout(t, PrintWatchStatus)
	testutil.AssertContains(t, enabledOut, "config hud=on, monitor=-1")
}

func TestApplySubsystemDescriptorAndHooks(t *testing.T) {
	testutil.SetupEnv(t)

	desc := Subsystem()
	if !desc.ShouldSkipNotice([]string{FlagWatchWorker}) || !desc.ShouldSkipNotice([]string{FlagWatchEnsure}) {
		t.Fatal("expected ShouldSkipNotice true for internal watch flags")
	}
	if desc.ShouldSkipNotice([]string{"patch.md"}) {
		t.Fatal("expected ShouldSkipNotice false for regular file invocation")
	}

	idleOut := testutil.CaptureStdout(t, func() {
		desc.SetHUD("off")
		desc.SetHUD("invalid")
	})
	if idleOut != "" {
		t.Fatalf("expected silent no-op when watcher is idle, got %q", idleOut)
	}

	comp := desc.Complete(subsystem.CompletionRequest{ArgIndex: 2})
	if len(comp) == 0 || comp[len(comp)-1] != subsystem.CompleteFilesDirective {
		t.Fatalf("unexpected apply completions: %v", comp)
	}
}
