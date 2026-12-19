package port

import (
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestPortCLIWrapper(t *testing.T) {
	testutil.SetupEnv(t)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"nil_args", nil, 0},
		{"help_cmd", []string{"help"}, 0},
		{"help_long", []string{"--help"}, 0},
		{"help_short", []string{"-h"}, 0},
		{"invalid_subcmd", []string{"invalid-subcmd"}, 1},
		{"list_out_of_range", []string{"list", "99999"}, 1},
		{"list_non_numeric", []string{"list", "abc"}, 1},
		{"kill_zero", []string{"kill", "0"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	desc := Subsystem()
	comp := desc.Complete(subsystem.CompletionRequest{ArgIndex: 2})
	if len(comp) == 0 || comp[0] != "list" {
		t.Fatalf("unexpected port completions: %v", comp)
	}
	diags := desc.Diagnose(subsystem.DoctorContext{})
	if len(diags) != 1 || diags[0].Section != subsystem.SectionEnvironment {
		t.Fatalf("unexpected port environment diagnostics: %+v", diags)
	}
}
