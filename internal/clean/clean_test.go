package clean

import (
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestCleanCLIWrapper(t *testing.T) {
	testutil.SetupEnv(t)

	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"short_help", []string{"-h"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	desc := Subsystem()
	if comp := desc.Complete(subsystem.CompletionRequest{ArgIndex: 2}); len(comp) == 0 {
		t.Fatal("expected clean completions")
	}
	diags := desc.Diagnose(subsystem.DoctorContext{})
	if len(diags) == 0 || diags[0].Section != subsystem.SectionEnvironment {
		t.Fatalf("unexpected clean environment diagnostics: %+v", diags)
	}
}
