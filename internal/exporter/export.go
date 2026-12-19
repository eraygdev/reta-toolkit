package exporter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	libexport "github.com/eraygdev/reta-export"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	exportModulePath     = "github.com/eraygdev/reta-export"
	internalExportErrMsg = "'reta export' cannot be run directly. Use 'make export' in a reta project instead."
)

func buildDeps() libexport.Deps {
	return libexport.Deps{
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		HomeDir:          paths.HomeDir,
		ConfirmYes:       ui.ConfirmYes,
		RequireSignature: retasign.RequireSignatureForPath,
		CopyFile: func(path string) error {
			return clip.CopyFileTo(os.Stderr, path)
		},
	}
}

func wrapExportError(err error) error {
	if err == nil {
		return nil
	}
	var exitCoder libexport.ExitCoder
	if errors.As(err, &exitCoder) {
		if msg := exitCoder.Error(); msg != "" {
			return cli.Exit(exitCoder.ExitCode(), "%s", msg)
		}
		return cli.Exit(exitCoder.ExitCode(), "")
	}
	return cli.Wrap(1, err, "export")
}

// Run exports project files via reta-export.
func Run(args []string) error {
	return runInvocation(subsystem.Invocation{Command: "export", Args: args})
}

func runInvocation(inv subsystem.Invocation) error {
	_, err := libexport.Execute(libexport.ExecuteRequest{
		Subcommand: inv.Command,
		Args:       inv.Args,
	}, buildDeps())
	return wrapExportError(err)
}

func scaffoldExport(req subsystem.ScaffoldRequest) ([]subsystem.ScaffoldFileResult, error) {
	plan, err := libexport.Scaffold(libexport.ScaffoldOptions{
		Root:   req.TargetDir,
		Update: req.IsUpdate,
	})
	if err != nil {
		return nil, err
	}

	results := make([]subsystem.ScaffoldFileResult, 0, len(plan.Files))
	for _, spec := range plan.Files {
		dst := filepath.Join(req.TargetDir, filepath.FromSlash(spec.RelPath))
		mode := spec.Mode
		if mode == 0 {
			mode = fsutil.DefaultFilePerm
		}

		switch spec.Action {
		case "unchanged":
			detail := "exists"
			if req.IsUpdate {
				detail = "already up to date"
			}
			results = append(results, subsystem.ScaffoldFileResult{
				Name:   spec.RelPath,
				Status: subsystem.ScaffoldSkipped,
				Detail: detail,
			})
		case "create":
			if req.IsUpdate && req.IsDryRun {
				results = append(results, subsystem.ScaffoldFileResult{
					Name:    spec.RelPath + " (create)",
					Status:  subsystem.ScaffoldPlanned,
					Content: string(spec.Content),
				})
				continue
			}
			if err := fsutil.WriteFileWithDir(dst, spec.Content, mode); err != nil {
				return nil, fmt.Errorf("writing %s: %w", dst, err)
			}
			detail := ""
			if req.IsUpdate {
				detail = "created"
			}
			results = append(results, subsystem.ScaffoldFileResult{
				Name:   spec.RelPath,
				Status: subsystem.ScaffoldCreated,
				Detail: detail,
			})
		case "update":
			if req.IsDryRun {
				results = append(results, subsystem.ScaffoldFileResult{
					Name:    spec.RelPath,
					Status:  subsystem.ScaffoldPlanned,
					Content: string(spec.Content),
				})
				continue
			}
			if err := fsutil.WriteFileWithDir(dst, spec.Content, mode); err != nil {
				return nil, fmt.Errorf("writing %s: %w", dst, err)
			}
			results = append(results, subsystem.ScaffoldFileResult{
				Name:   spec.RelPath,
				Status: subsystem.ScaffoldUpdated,
			})
		}
	}
	return results, nil
}

func completeExport(req subsystem.CompletionRequest) []string {
	cursorIdx := 0
	if req.ArgIndex >= 2 {
		cursorIdx = req.ArgIndex - 2
	}
	res := libexport.Complete(context.Background(), req.Words, cursorIdx)
	switch res.Directive {
	case libexport.CompletionDirectiveFallbackDirs:
		return []string{subsystem.CompleteDirsDirective}
	case libexport.CompletionDirectiveFallbackFiles:
		return []string{subsystem.CompleteFilesDirective}
	case libexport.CompletionDirectiveNoMatches:
		return nil
	default:
		return res.Candidates
	}
}

func diagnoseExport(ctx subsystem.DoctorContext) []subsystem.Diagnostic {
	var diags []subsystem.Diagnostic
	if ctx.RetaBin != "" {
		if err := subsystem.RunParityProbe(ctx.RetaBin, []string{"RETA_INTERNAL=1"}, "export", "--help"); err != nil {
			diags = append(diags, subsystem.Diagnostic{
				Section: subsystem.SectionIntegrations,
				Status:  subsystem.StatusFail,
				Message: "export wrapper parity (reta-export) failed (run 'reta update --local' or reinstall)",
			})
		} else {
			diags = append(diags, subsystem.Diagnostic{
				Section: subsystem.SectionIntegrations,
				Status:  subsystem.StatusOK,
				Message: "export wrapper parity (reta-export)",
			})
		}
	}

	isSignedProject := retasign.ReadSignatureID(".") != ""
	libDiags := libexport.Diagnose(context.Background(), libexport.DoctorContext{
		Root:    ".",
		HomeDir: paths.HomeDir,
	})
	for _, d := range libDiags {
		if !isSignedProject && (d.Name == "root" || d.Name == "exports_dir" || d.Name == "config") {
			continue
		}
		var status subsystem.DiagnosticStatus
		switch d.Status {
		case libexport.DiagnosticOK:
			status = subsystem.StatusOK
		case libexport.DiagnosticWarn:
			status = subsystem.StatusWarn
		case libexport.DiagnosticError:
			status = subsystem.StatusFail
		default:
			status = subsystem.StatusDim
		}
		msg := d.Message
		if len(d.Details) > 0 {
			msg = fmt.Sprintf("%s (%s)", msg, strings.Join(d.Details, "; "))
		}
		diags = append(diags, subsystem.Diagnostic{
			Section: subsystem.SectionIntegrations,
			Status:  status,
			Message: msg,
		})
	}
	return diags
}

// Subsystem returns export subsystem descriptor.
func Subsystem() subsystem.Descriptor {
	return subsystem.Descriptor{
		Name:             "export",
		Aliases:          []string{"export-context"},
		Prefixes:         []string{"export-"},
		ModulePath:       exportModulePath,
		Hidden:           true,
		InternalOnly:     true,
		InternalErrorMsg: internalExportErrMsg,
		Run:              runInvocation,
		Scaffold:         scaffoldExport,
		Complete:         completeExport,
		Diagnose:         diagnoseExport,
	}
}
