package port

import (
	"context"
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

func wrapSystemError(err error) error {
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

// Run executes the port command via reta-system.
func Run(args []string) error {
	return wrapSystemError(libsystem.Execute(libsystem.ExecuteRequest{
		Subcommand: "port",
		Args:       args,
	}, buildDeps()))
}

func completePort(req subsystem.CompletionRequest) []string {
	cursorIdx := 0
	if req.ArgIndex >= 2 {
		cursorIdx = req.ArgIndex - 2
	}
	res := libsystem.Complete(context.Background(), "port", req.Words, cursorIdx)
	if res.Directive == libsystem.CompletionDirectiveNoMatches {
		return nil
	}
	out := make([]string, 0, len(res.Candidates)+1)
	out = append(out, res.Candidates...)
	switch res.Directive {
	case libsystem.CompletionDirectiveFallbackFiles:
		out = append(out, subsystem.CompleteFilesDirective)
	case libsystem.CompletionDirectiveFallbackDirs:
		out = append(out, subsystem.CompleteDirsDirective)
	}
	return out
}

func diagnosePort(ctx subsystem.DoctorContext) []subsystem.Diagnostic {
	var diags []subsystem.Diagnostic
	libDiags := libsystem.Diagnose(context.Background(), libsystem.DoctorContext{
		Subcommand: "port",
		Root:       ".",
		HomeDir:    paths.HomeDir,
	}, buildDeps())
	for _, d := range libDiags {
		var status subsystem.DiagnosticStatus
		switch d.Status {
		case libsystem.DiagnosticOK:
			status = subsystem.StatusOK
		case libsystem.DiagnosticWarn:
			status = subsystem.StatusWarn
		case libsystem.DiagnosticError:
			status = subsystem.StatusFail
		default:
			status = subsystem.StatusDim
		}
		section := subsystem.SectionIntegrations
		if d.Section == libsystem.SectionEnvironment {
			section = subsystem.SectionEnvironment
		}
		diags = append(diags, subsystem.Diagnostic{
			Section: section,
			Status:  status,
			Message: d.Message,
		})
	}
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
			return wrapSystemError(libsystem.Execute(libsystem.ExecuteRequest{
				Subcommand: inv.Command,
				Args:       inv.Args,
			}, buildDeps()))
		},
		Complete: completePort,
		Diagnose: diagnosePort,
	}
}
