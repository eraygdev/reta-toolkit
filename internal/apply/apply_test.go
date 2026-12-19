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

func TestApplyCLIWrapperAndUndoIntegration(t *testing.T) {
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
		{"watch_with_undo", []string{"--watch", "--undo"}, 2},
		{"watch_disabled", []string{"--watch"}, 1},
		{"watch_status", []string{"--watch-status"}, 0},
		{"watch_stop_idle", []string{"--watch-stop"}, 0},
		{"watch_ensure_disabled", []string{"--watch-ensure"}, 0},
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

func TestApplyWatchStatusConfigAndSubsystemHooks(t *testing.T) {
	testutil.SetupEnv(t)

	stoppedOut := testutil.CaptureStdout(t, func() {
		testutil.AssertExitCode(t, Run([]string{"--watch-status"}), 0)
	})
	testutil.AssertContains(t, stoppedOut, "stopped (config hud=off, monitor=0)")

	testutil.AssertExitCode(t, config.Run([]string{"hud", "on"}), 0)
	testutil.AssertExitCode(t, config.Run([]string{"--", "hud-monitor", "-1"}), 0)
	enabledOut := testutil.CaptureStdout(t, func() {
		testutil.AssertExitCode(t, Run([]string{"--watch-status"}), 0)
	})
	testutil.AssertContains(t, enabledOut, "config hud=on, monitor=-1")

	desc := Subsystem()
	if !desc.ShouldSkipNotice([]string{libapply.FlagWatchWorker}) || !desc.ShouldSkipNotice([]string{libapply.FlagWatchEnsure}) {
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
	if desc.WatchIsRunning() {
		t.Fatal("expected WatchIsRunning() == false when idle")
	}
	if stopped, _, err := desc.WatchStop(); err != nil || stopped {
		t.Fatalf("WatchStop() = (%v, %v), want (false, nil)", stopped, err)
	}

	comp := desc.Complete(subsystem.CompletionRequest{ArgIndex: 2})
	if len(comp) == 0 || comp[len(comp)-1] != subsystem.CompleteFilesDirective {
		t.Fatalf("unexpected apply completions: %v", comp)
	}

	diags := desc.Diagnose(subsystem.DoctorContext{})
	if len(diags) == 0 {
		t.Fatal("expected non-empty diagnostics from reta-apply")
	}
	for _, d := range diags {
		if d.Status == subsystem.StatusFail {
			t.Fatalf("unexpected apply diagnostic failure: %+v", d)
		}
	}
}
