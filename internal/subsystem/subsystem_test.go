package subsystem

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDescriptorMatches(t *testing.T) {
	desc := Descriptor{
		Name:     "export",
		Aliases:  []string{"export-context"},
		Prefixes: []string{"export-"},
	}

	cases := []struct {
		cmd  string
		want bool
	}{
		{"export", true},
		{"export-context", true},
		{"export-code", true},
		{"export-c", true},
		{"", false},
		{"exporter", false},
		{"clean", false},
	}

	for _, tc := range cases {
		if got := desc.Matches(tc.cmd); got != tc.want {
			t.Fatalf("Matches(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

func TestRunParityProbe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX script probe skipped on Windows")
	}
	bin := filepath.Join(t.TempDir(), "probe")
	script := "#!/bin/sh\n[ \"$NO_COLOR\" = \"1\" ] && [ \"$1\" = \"--help\" ] && exit 0\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RunParityProbe(bin, nil, "--help"); err != nil {
		t.Fatalf("RunParityProbe(--help) failed: %v", err)
	}
	if err := RunParityProbe(bin, nil, "--bad"); err == nil {
		t.Fatal("expected RunParityProbe(--bad) to fail")
	}
}
