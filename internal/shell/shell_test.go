package shell

import (
	"runtime"
	"testing"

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
		shell      string
		want       string
		extraFlags []string
	}{
		{"bash", "_reta_completions", []string{"hud-monitor", "--watch", "--watch-stop", "--watch-status", "--redo", "clean)", "list kill docker ps help"}},
		{"zsh", "#compdef reta", []string{"hud-monitor", "--watch", "--watch-stop", "--watch-status", "--redo", "clean)", "list kill docker ps help"}},
		{"powershell", "Register-ArgumentCompleter", []string{"'port'", "'clean'", "'list'", "'kill'", "'docker'"}},
	}

	for _, tc := range cases {
		t.Run(tc.shell, func(t *testing.T) {
			err, out := testutil.CaptureStdoutErr(t, func() error {
				return RunCompletion([]string{tc.shell})
			})
			testutil.AssertExitCode(t, err, 0)
			testutil.AssertContains(t, out, tc.want)
			for _, cmd := range allCommands {
				testutil.AssertContains(t, out, cmd)
			}
			for _, flag := range tc.extraFlags {
				testutil.AssertContains(t, out, flag)
			}
		})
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
