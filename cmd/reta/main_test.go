package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/modules"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestCommandsRegistryAndHelp(t *testing.T) {
	testutil.SetupEnv(t)

	seen := make(map[string]bool)
	for _, cmd := range commands {
		if cmd.Name == "" || cmd.Desc == "" || cmd.Group == "" || cmd.Run == nil {
			t.Fatalf("invalid command metadata: %+v", cmd)
		}
		if seen[cmd.Name] {
			t.Fatalf("duplicate command name: %s", cmd.Name)
		}
		seen[cmd.Name] = true

		if findCommand(cmd.Name) == nil {
			t.Fatalf("findCommand(%q) returned nil", cmd.Name)
		}
		for _, alias := range cmd.Aliases {
			found := findCommand(alias)
			if found == nil || found.Name != cmd.Name {
				t.Fatalf("findCommand(%q) = %+v, want %q", alias, found, cmd.Name)
			}
		}
		if err := cmd.Run([]string{"--help"}); err != nil {
			t.Fatalf("command %q --help returned error: %v, want nil", cmd.Name, err)
		}
	}

	if findCommand("does-not-exist") != nil {
		t.Fatal("expected nil for unknown command")
	}

	for _, desc := range modules.Visible() {
		handled, err := dispatchSubsystemHelp(desc.Name)
		if !handled || err != nil {
			t.Fatalf("dispatchSubsystemHelp(%q) = (%v, %v)", desc.Name, handled, err)
		}
		for _, alias := range desc.Aliases {
			handled, err = dispatchSubsystemHelp(alias)
			if !handled || err != nil {
				t.Fatalf("dispatchSubsystemHelp(%q) = (%v, %v)", alias, handled, err)
			}
		}
	}
	if handled, err := dispatchSubsystemHelp("does-not-exist"); handled || err != nil {
		t.Fatalf("dispatchSubsystemHelp(unknown) = (%v, %v), want (false, nil)", handled, err)
	}
}

func TestShouldWarnOutdatedTemplate(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		args []string
		want bool
	}{
		{"skip_init", "init", nil, false},
		{"skip_hint", "hint", nil, false},
		{"skip_template_check", "template-check", nil, false},
		{"skip_export", "export", nil, false},
		{"skip_export_context", "export-context", nil, false},
		{"skip_export_prefix", "export-code", nil, false},
		{"skip_check_secrets", "check-secrets", nil, false},
		{"skip_completion", "completion", nil, false},
		{"skip_shell_init", "shell-init", nil, false},
		{"skip_help", "help", nil, false},
		{"skip_complete", "__complete", nil, false},
		{"skip_long_help_flag", "env", []string{"--help"}, false},
		{"skip_short_help_flag", "env", []string{"-h"}, false},
		{"skip_watch_worker", "apply", []string{"--watch-worker"}, false},
		{"skip_watch_ensure", "apply", []string{"--watch-ensure"}, false},
		{"warn_normal_subcommand", "env", []string{"check"}, true},
		{"warn_apply_file", "apply", []string{"patch.md"}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldWarnOutdatedTemplate(tc.cmd, tc.args); got != tc.want {
				t.Fatalf("shouldWarnOutdatedTemplate(%q, %v) = %v, want %v", tc.cmd, tc.args, got, tc.want)
			}
		})
	}
}

func TestHiddenCommandsOmittedFromHelp(t *testing.T) {
	testutil.SetupEnv(t)

	internal := map[string]bool{
		"check-secrets":  true,
		"export":         true,
		"export-context": true,
		"hint":           true,
		"template-check": true,
	}

	for _, cmd := range commands {
		if internal[cmd.Name] {
			t.Fatalf("internal command %q must not be registered in public commands", cmd.Name)
		}
	}

	helpOut := testutil.CaptureStdout(t, func() {
		printMainHelp("0.3.0")
	})

	testutil.AssertContains(t, helpOut, "reta v0.3.0")
	for name := range internal {
		testutil.AssertNotContains(t, helpOut, "  "+name+" ")
	}
	for _, visible := range []string{"Setup", "Utilities", "Diagnostics", "init", "clean", "port", "apply", "doctor"} {
		testutil.AssertContains(t, helpOut, visible)
	}
	for _, desc := range modules.All() {
		if desc.Name == "export" {
			t.Setenv(internalEnvVar, internalEnvEnabled)
			if err := desc.Run(subsystem.Invocation{Command: "export-code", Args: []string{"--help"}}); err != nil {
				t.Fatalf("opaque export-code --help failed: %v", err)
			}
		}
	}
	if strings.Index(helpOut, "  init ") > strings.Index(helpOut, "  uninstall ") {
		t.Fatalf("expected Setup commands to preserve ascending order:\n%s", helpOut)
	}
}

func TestRunTemplateCheck(t *testing.T) {
	testutil.SetupEnv(t)
	dir := testutil.ChdirTemp(t)

	for _, flag := range []string{"--help", "-h"} {
		err, out := testutil.CaptureStdoutErr(t, func() error { return runTemplateCheck([]string{flag}) })
		testutil.AssertExitCode(t, err, 0)
		testutil.AssertContains(t, out, "reta template-check")
	}

	var checkErr error
	cleanStderr := testutil.CaptureStderr(t, func() { checkErr = runTemplateCheck(nil) })
	testutil.AssertExitCode(t, checkErr, 0)
	if cleanStderr != "" {
		t.Fatalf("expected empty stderr without .retasign, got %q", cleanStderr)
	}

	testutil.WriteFile(t, filepath.Join(dir, retasign.SignFilename), "RETA*rid111222333444r\ntemplate=0.0.1\n")
	warnStderr := testutil.CaptureStderr(t, func() { checkErr = runTemplateCheck(nil) })
	testutil.AssertExitCode(t, checkErr, 0)
	testutil.AssertContains(t, warnStderr, "v0.0.1")
	testutil.AssertContains(t, warnStderr, "reta init --update")
}

func TestHandleConfigHUDChangeIdleAndUnknown(t *testing.T) {
	testutil.SetupEnv(t)

	out := testutil.CaptureStdout(t, func() {
		modules.ApplyHUDSetting("off")
		modules.ApplyHUDSetting("invalid")
	})
	if out != "" {
		t.Fatalf("expected silent no-op when watcher is idle, got %q", out)
	}
}

func TestFlagHelpersAndRequireInternalEnv(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		flags    []string
		wantFlag bool
		wantHelp bool
	}{
		{"before_double_dash", []string{"--reset", "--", "hud"}, []string{"--reset"}, true, false},
		{"after_double_dash", []string{"hud", "--", "--reset", "-h"}, []string{"--reset"}, false, false},
		{"short_help_before_double_dash", []string{"hud", "-h", "--", "--reset"}, []string{"--reset"}, false, true},
		{"long_help_before_double_dash", []string{"--help", "--"}, []string{"--help"}, true, true},
		{"empty_args", nil, []string{"--reset"}, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasFlagBeforeDoubleDash(tc.args, tc.flags...); got != tc.wantFlag {
				t.Fatalf("hasFlagBeforeDoubleDash(%v, %v) = %v, want %v", tc.args, tc.flags, got, tc.wantFlag)
			}
			if got := hasHelpFlag(tc.args); got != tc.wantHelp {
				t.Fatalf("hasHelpFlag(%v) = %v, want %v", tc.args, got, tc.wantHelp)
			}
		})
	}

	t.Setenv(internalEnvVar, internalEnvEnabled)
	requireInternalEnv("must not exit when RETA_INTERNAL=1")
}
