package apply

import (
	"context"
	"errors"
	"os"

	libapply "github.com/eraygdev/reta-apply"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const applyModulePath = "github.com/eraygdev/reta-apply"

func buildDeps() libapply.Deps {
	return libapply.Deps{
		Stdout:         os.Stdout,
		Stderr:         os.Stderr,
		Stdin:          os.Stdin,
		ReadClipboard:  clip.ReadSystemClipboard,
		CheckClipboard: clip.ClipboardTool,
		Config: func() libapply.RuntimeConfig {
			rt := config.LoadRuntime()
			return libapply.RuntimeConfig{
				Editor:     rt.Editor,
				HUDEnabled: rt.HUDEnabled,
				HUDBrowser: rt.HUDBrowser,
				HUDMonitor: rt.HUDMonitor,
			}
		},
		IsProjectSigned: func(dir string) bool {
			return retasign.ReadSignatureID(dir) != ""
		},
		RequireProjectSigned: retasign.RequireSignature,
		CacheDir:             paths.CacheDir,
		TerminalsDir:         paths.TerminalsDir,
		WorkerArgs:           []string{"apply", libapply.FlagWatchWorker},
		NotifyOK: func(msg string) {
			ui.StatusOK(os.Stdout, msg)
		},
		NotifyWarn: func(msg string) {
			ui.StatusWarn(os.Stderr, msg)
		},
		NotifyErr: func(msg string) {
			ui.StatusErr(os.Stderr, msg)
		},
		NotifyDim: func(msg string) {
			ui.PrintDim(os.Stdout, msg)
		},
		NextSteps: ui.NextSteps,
	}
}

func wrapApplyError(err error) error {
	if err == nil {
		return nil
	}
	var exitCoder libapply.ExitCoder
	if errors.As(err, &exitCoder) {
		if msg := exitCoder.Error(); msg != "" {
			return cli.Exit(exitCoder.ExitCode(), "%s", msg)
		}
		return cli.Exit(exitCoder.ExitCode(), "")
	}
	return cli.Wrap(1, err, "apply")
}

// Run executes the apply command via reta-apply.
func Run(args []string) error {
	return wrapApplyError(libapply.Execute(libapply.ExecuteRequest{
		Subcommand: "apply",
		Args:       args,
	}, buildDeps()))
}

func setHUDState(val string) {
	libapply.SetHUDWithDeps(val, buildDeps())
}

func isWatcherRunning() bool {
	return libapply.WatcherStatus(buildDeps()).IsRunning
}

func stopWatcher() (bool, int, error) {
	return libapply.StopWatcher(buildDeps())
}

func completeApply(req subsystem.CompletionRequest) []string {
	cursorIdx := 0
	if req.ArgIndex >= 2 {
		cursorIdx = req.ArgIndex - 2
	}
	res := libapply.Complete(context.Background(), req.Words, cursorIdx)
	if res.Directive == libapply.CompletionDirectiveNoMatches {
		return nil
	}
	out := make([]string, 0, len(res.Candidates)+1)
	out = append(out, res.Candidates...)
	switch res.Directive {
	case libapply.CompletionDirectiveFallbackFiles:
		out = append(out, subsystem.CompleteFilesDirective)
	case libapply.CompletionDirectiveFallbackDirs:
		out = append(out, subsystem.CompleteDirsDirective)
	}
	return out
}

func diagnoseApply(ctx subsystem.DoctorContext) []subsystem.Diagnostic {
	var diags []subsystem.Diagnostic
	if ctx.RetaBin != "" {
		if err := subsystem.RunParityProbe(ctx.RetaBin, nil, "apply", "--help"); err != nil {
			diags = append(diags, subsystem.Diagnostic{
				Section: subsystem.SectionIntegrations,
				Status:  subsystem.StatusFail,
				Message: "apply wrapper parity (reta-apply) failed (run 'reta update --local' or reinstall)",
			})
		} else {
			diags = append(diags, subsystem.Diagnostic{
				Section: subsystem.SectionIntegrations,
				Status:  subsystem.StatusOK,
				Message: "apply wrapper parity (reta-apply)",
			})
		}
	}

	libDiags := libapply.Diagnose(context.Background(), libapply.DoctorContext{
		Root:    ".",
		HomeDir: paths.HomeDir,
	}, buildDeps())
	for _, d := range libDiags {
		var status subsystem.DiagnosticStatus
		switch d.Status {
		case libapply.DiagnosticOK:
			status = subsystem.StatusOK
		case libapply.DiagnosticWarn:
			status = subsystem.StatusWarn
		case libapply.DiagnosticError:
			status = subsystem.StatusFail
		default:
			status = subsystem.StatusDim
		}
		section := subsystem.SectionIntegrations
		if d.Name == "clipboard" {
			section = subsystem.SectionEnvironment
		}
		diags = append(diags, subsystem.Diagnostic{
			Section: section,
			Status:  status,
			Message: d.Message,
		})
	}
	return diags
}

// Subsystem returns apply subsystem descriptor.
func Subsystem() subsystem.Descriptor {
	return subsystem.Descriptor{
		Name:             "apply",
		Aliases:          []string{"a"},
		Desc:             "Interactively review and apply AI code edits.",
		Group:            "Utilities",
		Order:            54,
		ModulePath:       applyModulePath,
		ShouldSkipNotice: libapply.ShouldSkipTemplateNotice,
		Run: func(inv subsystem.Invocation) error {
			return wrapApplyError(libapply.Execute(libapply.ExecuteRequest{
				Subcommand: inv.Command,
				Args:       inv.Args,
			}, buildDeps()))
		},
		Complete:         completeApply,
		Diagnose:         diagnoseApply,
		SetHUD:           setHUDState,
		WatchIsRunning:   isWatcherRunning,
		WatchStop:        stopWatcher,
		WatchRestartArgs: libapply.RestartArgs(),
	}
}
