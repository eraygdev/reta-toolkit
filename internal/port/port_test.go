package port

import (
	"testing"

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
}
