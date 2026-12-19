package clean

import (
	"testing"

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
}
