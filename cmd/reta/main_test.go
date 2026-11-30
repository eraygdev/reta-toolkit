package main

import (
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestCommandsRegistryAndHelp(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "off")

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
		if err := cmd.Run([]string{"--help"}); err != nil {
			t.Fatalf("command %q --help returned error: %v, want nil", cmd.Name, err)
		}
	}

	if findCommand("does-not-exist") != nil {
		t.Fatal("expected nil for unknown command")
	}
}

func TestHiddenCommandsOmittedFromHelp(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")

	hidden := map[string]bool{
		"check-secrets": true,
		"export":        true,
		"hint":          true,
	}

	for _, cmd := range commands {
		if hidden[cmd.Name] && !cmd.Hidden {
			t.Fatalf("expected command %q to have Hidden: true", cmd.Name)
		}
		if !hidden[cmd.Name] && cmd.Hidden {
			t.Fatalf("command %q should not be marked Hidden", cmd.Name)
		}
	}
}
