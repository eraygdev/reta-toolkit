package clean

import (
	"errors"
	"os"

	libsystem "github.com/eraygdev/reta-system"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const systemModulePath = "github.com/eraygdev/reta-system"

func buildDeps() libsystem.Deps {
	return libsystem.Deps{
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		HomeDir:    paths.HomeDir,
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

// Run executes the clean command via reta-system.
func Run(args []string) error {
	err := libsystem.RunCleanWithDeps(args, buildDeps())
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
	return cli.Wrap(1, err, "clean")
}

func completeClean(_ subsystem.CompletionRequest) []string {
	return []string{"-h", "--help"}
}

func diagnoseClean(ctx subsystem.DoctorContext) []subsystem.Diagnostic {
	if ctx.RetaBin == "" {
		return nil
	}
	if err := subsystem.RunParityProbe(ctx.RetaBin, nil, "clean", "--help"); err != nil {
		return []subsystem.Diagnostic{{
			Section: subsystem.SectionIntegrations,
			Status:  subsystem.StatusFail,
			Message: "clean wrapper parity (reta-system) failed (run 'reta update --local' or reinstall)",
		}}
	}
	return []subsystem.Diagnostic{{
		Section: subsystem.SectionIntegrations,
		Status:  subsystem.StatusOK,
		Message: "clean wrapper parity (reta-system)",
	}}
}

// Subsystem returns clean subsystem descriptor.
func Subsystem() subsystem.Descriptor {
	return subsystem.Descriptor{
		Name:       "clean",
		Desc:       "Safe system cleanup with before/after disk and RAM summary.",
		Group:      "Utilities",
		Order:      10,
		ModulePath: systemModulePath,
		Run: func(inv subsystem.Invocation) error {
			return Run(inv.Args)
		},
		Complete: completeClean,
		Diagnose: diagnoseClean,
	}
}
