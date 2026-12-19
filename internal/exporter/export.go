package exporter

import (
	"errors"
	"os"

	libexport "github.com/eraygdev/reta-export"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

func buildDeps() libexport.Deps {
	return libexport.Deps{
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		HomeDir:          paths.HomeDir,
		ConfirmYes:       ui.ConfirmYes,
		RequireSignature: retasign.RequireSignatureForPath,
	}
}

// EnsureExportIgnoreSections adds missing .exportignore headings.
func EnsureExportIgnoreSections(content string) (string, bool) {
	return libexport.EnsureExportIgnoreSections(content)
}

// Run exports project files via reta-export.
func Run(args []string) error {
	err := libexport.RunWithDeps(args, buildDeps())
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
