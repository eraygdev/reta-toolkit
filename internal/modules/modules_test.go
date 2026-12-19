package modules

import (
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestRegistryAndContractCoverage(t *testing.T) {
	testutil.SetupEnv(t)

	all := All()
	if len(all) != 4 {
		t.Fatalf("expected 4 registered subsystems, got %d", len(all))
	}

	seen := make(map[string]bool)
	for _, desc := range all {
		if desc.Name == "" || desc.Run == nil || desc.Complete == nil || desc.Diagnose == nil {
			t.Fatalf("incomplete subsystem descriptor: %+v", desc)
		}
		if seen[desc.Name] {
			t.Fatalf("duplicate subsystem name: %s", desc.Name)
		}
		seen[desc.Name] = true

		if !desc.InternalOnly {
			if err := desc.Run(subsystem.Invocation{Command: desc.Name, Args: []string{"--help"}}); err != nil {
				t.Fatalf("subsystem %q --help failed: %v", desc.Name, err)
			}
		}
	}

	matchCases := []struct {
		cmd      string
		wantName string
		wantOK   bool
	}{
		{"apply", "apply", true},
		{"a", "apply", true},
		{"port", "port", true},
		{"clean", "clean", true},
		{"export", "export", true},
		{"export-context", "export", true},
		{"export-code", "export", true},
		{"unknown", "", false},
	}
	for _, tc := range matchCases {
		desc, ok := Match(tc.cmd)
		if ok != tc.wantOK || desc.Name != tc.wantName {
			t.Fatalf("Match(%q) = (%q, %v), want (%q, %v)", tc.cmd, desc.Name, ok, tc.wantName, tc.wantOK)
		}
	}

	for _, desc := range Visible() {
		if desc.Hidden {
			t.Fatalf("Visible() returned hidden subsystem %q", desc.Name)
		}
	}
}
