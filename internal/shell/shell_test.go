package shell

import (
	"reflect"
	"runtime"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestRunShellInitOutputs(t *testing.T) {
	testutil.SilenceStdio(t)

	cases := []struct {
		shell     string
		wantParts []string
	}{
		{"bash", []string{"rcd()", "reta search", "--watch-ensure"}},
		{"zsh", []string{"rcd()", "reta search", "--watch-ensure"}},
		{"powershell", []string{"function rcd", "Set-Location", "watch.json", "terminals", "--watch-ensure"}},
	}

	for _, tc := range cases {
		t.Run(tc.shell, func(t *testing.T) {
			err, out := testutil.CaptureStdoutErr(t, func() error {
				return RunShellInit([]string{tc.shell})
			})
			testutil.AssertExitCode(t, err, 0)
			for _, w := range tc.wantParts {
				testutil.AssertContains(t, out, w)
			}
		})
	}
}

func TestRunCompletionOutputs(t *testing.T) {
	testutil.SilenceStdio(t)

	cases := []struct {
		shell string
		want  []string
	}{
		{"bash", []string{"_reta_completions", "reta __complete bash", "__files__", "__dirs__"}},
		{"zsh", []string{"#compdef reta", "reta __complete zsh", "_files", "_directories"}},
		{"powershell", []string{"Register-ArgumentCompleter", "reta __complete powershell", "CompletionResult"}},
	}

	for _, tc := range cases {
		t.Run(tc.shell, func(t *testing.T) {
			err, out := testutil.CaptureStdoutErr(t, func() error {
				return RunCompletion([]string{tc.shell})
			})
			testutil.AssertExitCode(t, err, 0)
			for _, w := range tc.want {
				testutil.AssertContains(t, out, w)
			}
		})
	}
}

func TestDynamicCompleteProtocol(t *testing.T) {
	testutil.SilenceStdio(t)

	top := ComputeCompletions([]string{"bash", "1", ""})
	for _, want := range []string{"init", "port", "clean", "apply", "a", "--version"} {
		found := false
		for _, cand := range top {
			if cand == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("top-level completions missing %q: %v", want, top)
		}
	}

	cases := []struct {
		name      string
		args      []string
		wantItems []string
	}{
		{"port_subcommands", []string{"bash", "2", "port", ""}, []string{"list", "kill", "docker", "ps", "help"}},
		{"port_prefix_filter", []string{"zsh", "2", "port", "do"}, []string{"docker"}},
		{"clean_flags", []string{"powershell", "2", "clean", "-"}, []string{"-h", "--help"}},
		{"apply_flags_and_files", []string{"bash", "2", "apply", "--w"}, []string{"--watch", "--watch-fg", "--watch-stop", "--watch-status", subsystem.CompleteFilesDirective}},
		{"export_prefix_dirs", []string{"bash", "3", "export-code", "--dir", ""}, []string{subsystem.CompleteDirsDirective}},
		{"config_hud_monitor", []string{"bash", "3", "config", "hud-monitor", ""}, []string{"-1", "0", "1"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeCompletions(tc.args)
			for _, w := range tc.wantItems {
				matched := false
				for _, item := range got {
					if item == w {
						matched = true
						break
					}
				}
				if !matched {
					t.Fatalf("ComputeCompletions(%v) = %v, missing %q", tc.args, got, w)
				}
			}
		})
	}

	if got := ComputeCompletions([]string{"bash", "0"}); got != nil {
		t.Fatalf("expected nil for invalid index, got %v", got)
	}
	if !reflect.DeepEqual(ComputeCompletions([]string{"bash", "3", "config", "agents-template", ""}), []string{subsystem.CompleteFilesDirective}) {
		t.Fatal("expected file directive for config agents-template")
	}

	err, printed := testutil.CaptureStdoutErr(t, func() error {
		return RunComplete([]string{"bash", "2", "port", "k"})
	})
	testutil.AssertExitCode(t, err, 0)
	if printed != "kill\n" {
		t.Fatalf("RunComplete = %q, want kill\\n", printed)
	}
}

func TestShellHelpErrorsAndAutoDetect(t *testing.T) {
	testutil.SilenceStdio(t)

	errCases := []struct {
		name string
		fn   func([]string) error
		args []string
		code int
	}{
		{"shell_init_help", RunShellInit, []string{"--help"}, 0},
		{"completion_help", RunCompletion, []string{"--help"}, 0},
		{"shell_init_unsupported", RunShellInit, []string{"fish"}, 2},
		{"completion_unsupported", RunCompletion, []string{"tcsh"}, 2},
		{"shell_init_extra_arg", RunShellInit, []string{"bash", "extra"}, 2},
		{"completion_extra_arg", RunCompletion, []string{"bash", "extra"}, 2},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, tc.fn(tc.args), tc.code)
		})
	}

	if runtime.GOOS != "windows" {
		t.Setenv("SHELL", "/bin/zsh")
		err, initOut := testutil.CaptureStdoutErr(t, func() error { return RunShellInit(nil) })
		testutil.AssertExitCode(t, err, 0)
		testutil.AssertContains(t, initOut, "rcd()")

		err, compOut := testutil.CaptureStdoutErr(t, func() error { return RunCompletion(nil) })
		testutil.AssertExitCode(t, err, 0)
		testutil.AssertContains(t, compOut, "#compdef reta")
	}
}
