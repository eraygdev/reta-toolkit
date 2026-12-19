package port

import (
	"errors"
	"os"
	"os/exec"
	"runtime"

	libsystem "github.com/eraygdev/reta-system"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const systemModulePath = "github.com/eraygdev/reta-system"

func buildDeps() libsystem.Deps {
	return libsystem.Deps{
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		NotifyOK:   ui.StatusOK,
		NotifyWarn: ui.StatusWarn,
		NotifyFail: ui.StatusFail,
		NotifyErr:  ui.StatusErr,
		NotifyDim:  ui.PrintDim,
		ConfirmYes: ui.ConfirmYes,
		ReadLine:   ui.ReadLine,
		NextSteps:  ui.NextStepsTo,
		Colors: func() libsystem.Palette {
			c := ui.Colors()
			return libsystem.Palette{
				Bold:   c.Bold,
				Dim:    c.Dim,
				Cyan:   c.Cyan,
				Green:  c.Green,
				Yellow: c.Yellow,
				Red:    c.Red,
				Reset:  c.Reset,
			}
		},
	}
}

// Run executes the port command via reta-system.
func Run(args []string) error {
	err := libsystem.RunPortWithDeps(args, buildDeps())
	if err == nil {
		return nil
	}
	var exitCoder libsystem.ExitCoder
	if errors.As(err, &exitCoder) {
		if msg := exitCoder.Error(); msg != "" {
			return cli.Exit(exitCoder.ExitCode(), "%s", msg)
		}
		return cli.Exit(exitCoder.ExitCode(), "")
	}
	return cli.Wrap(1, err, "port command")
}

func completePort(req subsystem.CompletionRequest) []string {
	if req.ArgIndex <= 2 {
		return []string{"list", "kill", "docker", "ps", "help", "-h", "--help"}
	}
	return []string{"-h", "--help"}
}

func portBackendDiagnostic() subsystem.Diagnostic {
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("ss"); err == nil {
			return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusOK, Message: "ss available (reta port)"}
		}
		if _, err := exec.LookPath("lsof"); err == nil {
			return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusOK, Message: "lsof available (reta port)"}
		}
		return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusFail, Message: "neither ss nor lsof found (reta port won't work)"}
	case "darwin":
		if _, err := exec.LookPath("lsof"); err == nil {
			return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusOK, Message: "lsof available (reta port)"}
		}
		return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusFail, Message: "lsof not found (reta port won't work)"}
	case "windows":
		if _, err := exec.LookPath("netstat"); err == nil {
			return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusOK, Message: "netstat available (reta port)"}
		}
		return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusFail, Message: "netstat not found (reta port won't work)"}
	default:
		return subsystem.Diagnostic{Section: subsystem.SectionEnvironment, Status: subsystem.StatusWarn, Message: "port inspection support unknown on " + runtime.GOOS}
	}
}

func diagnosePort(ctx subsystem.DoctorContext) []subsystem.Diagnostic {
	diags := []subsystem.Diagnostic{portBackendDiagnostic()}
	if ctx.RetaBin != "" {
		if err := subsystem.RunParityProbe(ctx.RetaBin, nil, "port", "--help"); err != nil {
			diags = append(diags, subsystem.Diagnostic{
				Section: subsystem.SectionIntegrations,
				Status:  subsystem.StatusFail,
				Message: "port wrapper parity (reta-system) failed (run 'reta update --local' or reinstall)",
			})
		} else {
			diags = append(diags, subsystem.Diagnostic{
				Section: subsystem.SectionIntegrations,
				Status:  subsystem.StatusOK,
				Message: "port wrapper parity (reta-system)",
			})
		}
	}
	return diags
}

// Subsystem returns port subsystem descriptor.
func Subsystem() subsystem.Descriptor {
	return subsystem.Descriptor{
		Name:       "port",
		Desc:       "List listening ports, or kill a process on a specific port.",
		Group:      "Utilities",
		Order:      50,
		ModulePath: systemModulePath,
		Run: func(inv subsystem.Invocation) error {
			return Run(inv.Args)
		},
		Complete: completePort,
		Diagnose: diagnosePort,
	}
}
