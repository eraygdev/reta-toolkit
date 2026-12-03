package shell

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestShellScriptsParseWithHostShells(t *testing.T) {
	testutil.SilenceStdio(t)

	const psCheck = `$errors = $null; $null = [System.Management.Automation.Language.Parser]::ParseInput([Console]::In.ReadToEnd(), [ref]$null, [ref]$errors); if ($errors.Count -gt 0) { $errors | ForEach-Object { Write-Error $_.Message }; exit 1 }`

	shells := []struct {
		target  string
		skipWin bool
		bins    []string
		cmdArgs []string
	}{
		{"bash", true, []string{"bash"}, []string{"-n"}},
		{"zsh", false, []string{"zsh"}, []string{"-n"}},
		{"powershell", false, []string{"pwsh", "powershell"}, []string{"-NoProfile", "-Command", psCheck}},
	}

	generators := []struct {
		name string
		fn   func([]string) error
	}{
		{"shell-init", RunShellInit},
		{"completion", RunCompletion},
	}

	for _, sh := range shells {
		t.Run(sh.target, func(t *testing.T) {
			if sh.skipWin && runtime.GOOS == "windows" {
				t.Skip("bash check skipped on Windows")
			}
			binPath := ""
			for _, cand := range sh.bins {
				if p, err := exec.LookPath(cand); err == nil {
					binPath = p
					break
				}
			}
			if binPath == "" {
				t.Skipf("%s not available", sh.target)
			}

			for _, gen := range generators {
				t.Run(gen.name, func(t *testing.T) {
					err, out := testutil.CaptureStdoutErr(t, func() error { return gen.fn([]string{sh.target}) })
					testutil.AssertExitCode(t, err, 0)
					cmd := exec.Command(binPath, sh.cmdArgs...)
					cmd.Stdin = strings.NewReader(out)
					if cmdOutput, runErr := cmd.CombinedOutput(); runErr != nil {
						t.Fatalf("%s syntax check failed: %v\n%s", sh.target, runErr, string(cmdOutput))
					}
				})
			}
		})
	}
}
