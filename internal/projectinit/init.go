package projectinit

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/adopt"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/modules"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/search"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

func printHelp() {
	fmt.Println("Usage: reta init [DIR] [options]")
	fmt.Println("")
	fmt.Println("Scaffold reta templates or refresh the managed Makefile block and .retasign.")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  --convert      Convert existing Makefile to reta template without prompting")
	fmt.Println("  --update       Update managed Makefile block, .retasign, and changed agent file")
	fmt.Println("  -n, --dry-run  Preview --update changes without writing files")
	fmt.Println("  --no-backup    Skip creating Makefile.bak during --update")
	fmt.Println("  -h, --help     Show this help message")
	fmt.Println("")
	fmt.Println("Agent file settings (via 'reta config'):")
	fmt.Println("  reta config agents-file <name>       Rename file (default: AGENTS.md; \"\" disables)")
	fmt.Println("  reta config agents-template <path>   Fill file from a local prompt file")
}

type updateOptions struct {
	targetDir string
	dryRun    bool
	noBackup  bool
}

type initCounts struct {
	copied    int
	skipped   int
	converted int
}

func updateProjectMakefile(opts updateOptions) (wasUpdated bool, hasBackup bool, err error) {
	mkPath := filepath.Join(opts.targetDir, "Makefile")
	if !fsutil.FileExists(mkPath) {
		fresh := adopt.LoadTemplateHeader(false, false)
		if opts.dryRun {
			ui.PrintDryRun(os.Stdout, "Makefile (create)", fresh)
			return true, false, nil
		}
		if wErr := os.WriteFile(mkPath, []byte(fresh), fsutil.DefaultFilePerm); wErr != nil {
			return false, false, fmt.Errorf("writing %s: %w", mkPath, wErr)
		}
		ui.StatusOK(os.Stdout, "Makefile (created)")
		return true, false, nil
	}

	raw, err := os.ReadFile(mkPath)
	if err != nil {
		return false, false, fmt.Errorf("reading %s: %w", mkPath, err)
	}
	original := string(raw)
	if !adopt.AlreadyUsesReta(original) {
		ui.StatusSkip(os.Stdout, "Makefile (not managed by reta; run 'reta adopt-makefile')")
		return false, false, nil
	}

	updated, warnings, err := adopt.UpgradeManagedBlock(original, adopt.LoadManagedBlock())
	if err != nil {
		return false, false, fmt.Errorf("updating %s: %w", mkPath, err)
	}

	normalizedOrig := fsutil.NormalizeText(original)
	if updated == normalizedOrig {
		ui.StatusSkip(os.Stdout, "Makefile (already up to date)")
		return false, false, nil
	}
	for _, w := range warnings {
		ui.StatusWarn(os.Stdout, w)
	}

	if opts.dryRun {
		ui.PrintDryRun(os.Stdout, "Makefile", updated)
		return true, false, nil
	}

	if !opts.noBackup {
		backupPath := mkPath + ".bak"
		if bErr := os.WriteFile(backupPath, raw, fsutil.DefaultFilePerm); bErr != nil {
			return false, false, fmt.Errorf("writing backup %s: %w", backupPath, bErr)
		}
		hasBackup = true
	}
	if wErr := os.WriteFile(mkPath, []byte(updated), fsutil.DefaultFilePerm); wErr != nil {
		return false, false, fmt.Errorf("writing %s: %w", mkPath, wErr)
	}
	if hasBackup {
		ui.StatusOK(os.Stdout, "updated Makefile (backup: Makefile.bak)")
	} else {
		ui.StatusOK(os.Stdout, "updated Makefile")
	}
	return true, hasBackup, nil
}

func updateAgentsFile(opts updateOptions) (bool, error) {
	c := ui.Colors()
	agentsFile, agentsTemplate := config.LoadAgents()
	if agentsFile == "" || agentsTemplate == "" {
		return false, nil
	}

	tplPath := paths.ExpandTilde(agentsTemplate)
	tplInfo, err := os.Stat(tplPath)
	if err != nil || tplInfo.IsDir() {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (template not found: %s)", agentsFile, tplPath))
		return false, nil
	}

	tplData, err := os.ReadFile(tplPath)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", tplPath, err)
	}

	agentsDst := filepath.Join(opts.targetDir, filepath.FromSlash(agentsFile))
	dstInfo, err := os.Stat(agentsDst)
	if err != nil {
		if os.IsNotExist(err) {
			ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (not present; run 'reta init' to create)", agentsFile))
			return false, nil
		}
		return false, fmt.Errorf("checking %s: %w", agentsDst, err)
	}
	if dstInfo.IsDir() {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (path is a directory)", agentsFile))
		return false, nil
	}

	existingData, err := os.ReadFile(agentsDst)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", agentsDst, err)
	}

	if bytes.Equal(existingData, tplData) {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (already up to date)", agentsFile))
		return false, nil
	}

	if opts.dryRun {
		fmt.Printf("  %splan%s  %s (prompt changed; would confirm update from %s)\n", c.Cyan, c.Reset, agentsFile, tplPath)
		return true, nil
	}

	ui.StatusWarn(os.Stdout, fmt.Sprintf("%s differs from template (%s)", agentsFile, tplPath))
	confirmed := ui.ConfirmYes(os.Stdout, fmt.Sprintf("  Update %s from template? [y/N] ", agentsFile))
	if !ui.IsInteractiveTTY() {
		fmt.Println("")
	}
	if !confirmed {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (kept existing)", agentsFile))
		return false, nil
	}

	if err := os.WriteFile(agentsDst, tplData, fsutil.DefaultFilePerm); err != nil {
		return false, fmt.Errorf("writing %s: %w", agentsDst, err)
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("updated %s", agentsFile))
	return true, nil
}

func scaffoldSubsystemsInit(targetDir string, counts *initCounts) error {
	req := subsystem.ScaffoldRequest{
		TargetDir: targetDir,
		IsDryRun:  false,
		IsUpdate:  false,
	}
	for _, desc := range modules.All() {
		if desc.Scaffold == nil {
			continue
		}
		results, err := desc.Scaffold(req)
		if err != nil {
			return cli.Wrap(1, err, "scaffolding %s templates", desc.Name)
		}
		for _, res := range results {
			switch res.Status {
			case subsystem.ScaffoldSkipped:
				if res.Detail != "" {
					ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (%s)", res.Name, res.Detail))
				} else {
					ui.StatusSkip(os.Stdout, res.Name)
				}
				counts.skipped++
			default:
				ui.StatusOK(os.Stdout, res.Name)
				counts.copied++
			}
		}
	}
	return nil
}

func updateSubsystemTemplates(opts updateOptions) (bool, error) {
	req := subsystem.ScaffoldRequest{
		TargetDir: opts.targetDir,
		IsDryRun:  opts.dryRun,
		IsUpdate:  true,
	}
	anyUpdated := false
	for _, desc := range modules.All() {
		if desc.Scaffold == nil {
			continue
		}
		results, err := desc.Scaffold(req)
		if err != nil {
			return false, fmt.Errorf("updating %s templates: %w", desc.Name, err)
		}
		for _, res := range results {
			switch res.Status {
			case subsystem.ScaffoldPlanned:
				ui.PrintDryRun(os.Stdout, res.Name, res.Content)
				anyUpdated = true
			case subsystem.ScaffoldCreated:
				ui.StatusOK(os.Stdout, fmt.Sprintf("%s (created)", res.Name))
				anyUpdated = true
			case subsystem.ScaffoldUpdated:
				ui.StatusOK(os.Stdout, fmt.Sprintf("updated %s", res.Name))
				anyUpdated = true
			case subsystem.ScaffoldSkipped:
				if res.Detail != "" {
					ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (%s)", res.Name, res.Detail))
				} else {
					ui.StatusSkip(os.Stdout, res.Name)
				}
			}
		}
	}
	return anyUpdated, nil
}

func runUpdate(opts updateOptions) error {
	c := ui.Colors()
	fmt.Println("reta init --update")
	fmt.Printf("Target: %s\n", opts.targetDir)
	fmt.Println("")

	mkUpdated, hasBackup, err := updateProjectMakefile(opts)
	if err != nil {
		return cli.Wrap(1, err, "updating Makefile")
	}

	curVer := retasign.CurrentTemplateVersion()
	existingID := retasign.ReadSignatureID(opts.targetDir)
	existingVer := retasign.ReadTemplateVersion(opts.targetDir)
	sigUpdated := false

	if existingID != "" && existingVer == curVer && curVer != "" {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (already v%s)", retasign.SignFilename, curVer))
	} else if opts.dryRun {
		if existingID == "" {
			fmt.Printf("  %splan%s  %s (create v%s)\n", c.Cyan, c.Reset, retasign.SignFilename, curVer)
		} else {
			fmt.Printf("  %splan%s  %s (update template to v%s)\n", c.Cyan, c.Reset, retasign.SignFilename, curVer)
		}
		sigUpdated = true
	} else {
		if _, _, changed, sErr := retasign.UpdateSignatureVersion(opts.targetDir, curVer); sErr != nil {
			return cli.Wrap(1, sErr, "updating %s", retasign.SignFilename)
		} else if changed {
			ui.StatusOK(os.Stdout, fmt.Sprintf("updated %s (v%s)", retasign.SignFilename, curVer))
			sigUpdated = true
		}
	}

	subsystemsUpdated, err := updateSubsystemTemplates(opts)
	if err != nil {
		return cli.Wrap(1, err, "updating subsystem templates")
	}

	agentsUpdated, err := updateAgentsFile(opts)
	if err != nil {
		return cli.Wrap(1, err, "updating agents file")
	}

	if !opts.dryRun {
		search.RegisterDir(opts.targetDir)
	}

	fmt.Println("")
	if opts.dryRun {
		fmt.Println("Dry run complete. No files were modified.")
		return nil
	}
	if !mkUpdated && !sigUpdated && !subsystemsUpdated && !agentsUpdated {
		fmt.Println("Project is already up to date.")
		return nil
	}

	fmt.Println("Done.")
	var steps []string
	if mkUpdated {
		steps = append(steps, "make help          Verify updated targets")
	}
	if hasBackup {
		steps = append(steps, "rm Makefile.bak    Remove backup once verified")
	}
	ui.NextSteps(steps)
	return nil
}

func initExistingMakefile(dst string, shouldConvert, isTTY bool) (converted bool, err error) {
	existingData, readErr := os.ReadFile(dst)
	if readErr != nil {
		return false, cli.Wrap(1, readErr, "reading %s", dst)
	}
	if adopt.AlreadyUsesReta(string(existingData)) {
		ui.StatusSkip(os.Stdout, "Makefile (already uses base.mk)")
		return false, nil
	}
	doConvert := shouldConvert
	if !doConvert && isTTY {
		doConvert = ui.ConfirmYes(os.Stdout, "  Makefile already exists. Convert it to reta template? [y/N] ")
	}
	if !doConvert {
		ui.StatusSkip(os.Stdout, "Makefile (exists)")
		return false, nil
	}
	adoptRes, adoptErr := adopt.AdoptFile(dst, adopt.Options{SummaryOnly: true, NoHints: true, SkipSignature: true})
	if adoptErr != nil {
		return false, cli.Wrap(1, adoptErr, "converting Makefile")
	}
	if !adoptRes.Changed {
		return false, nil
	}
	ui.StatusOK(os.Stdout, "converted Makefile (backup: Makefile.bak)")
	return true, nil
}

func initTemplateEntries(targetDir string, shouldConvert, isTTY bool) (initCounts, error) {
	var counts initCounts
	entries, err := fs.ReadDir(reta.TemplatesFS, "templates")
	if err != nil {
		return counts, cli.Wrap(1, err, "reading embedded templates")
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		dst := filepath.Join(targetDir, name)

		if dstInfo, statErr := os.Stat(dst); statErr == nil {
			if name == "Makefile" && dstInfo.Mode().IsRegular() {
				wasConverted, mkErr := initExistingMakefile(dst, shouldConvert, isTTY)
				if mkErr != nil {
					return counts, mkErr
				}
				if wasConverted {
					counts.converted++
				} else {
					counts.skipped++
				}
				continue
			}
			ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (exists)", name))
			counts.skipped++
			continue
		}

		if name == "Makefile" {
			content := adopt.LoadTemplateHeader(false, false)
			if err := os.WriteFile(dst, []byte(content), fsutil.DefaultFilePerm); err != nil {
				return counts, cli.Wrap(1, err, "writing %s", dst)
			}
			ui.StatusOK(os.Stdout, fmt.Sprintf("%s (dynamic)", name))
			counts.copied++
			continue
		}

		tplBytes, err := fs.ReadFile(reta.TemplatesFS, "templates/"+name)
		if err != nil {
			return counts, cli.Wrap(1, err, "reading template %s", name)
		}
		if err := os.WriteFile(dst, tplBytes, fsutil.DefaultFilePerm); err != nil {
			return counts, cli.Wrap(1, err, "writing %s", dst)
		}
		ui.StatusOK(os.Stdout, name)
		counts.copied++
	}
	return counts, nil
}

func initAgentsEntry(targetDir string, counts *initCounts) error {
	agentsFile, agentsTemplate := config.LoadAgents()
	if agentsFile == "" {
		return nil
	}
	agentsDst := filepath.Join(targetDir, filepath.FromSlash(agentsFile))
	if fsutil.FileExists(agentsDst) {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (exists)", agentsFile))
		counts.skipped++
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(agentsDst), fsutil.DefaultDirPerm); err != nil {
		return cli.Wrap(1, err, "creating directory for %s", agentsDst)
	}
	var content []byte
	note := "(empty)"
	if agentsTemplate != "" {
		tplPath := paths.ExpandTilde(agentsTemplate)
		if data, readErr := os.ReadFile(tplPath); readErr == nil {
			content = data
			note = "(from template)"
		} else {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("%s (template not found: %s; created empty)", agentsFile, tplPath))
			note = ""
		}
	}
	if err := os.WriteFile(agentsDst, content, fsutil.DefaultFilePerm); err != nil {
		return cli.Wrap(1, err, "writing %s", agentsDst)
	}
	if note != "" {
		ui.StatusOK(os.Stdout, fmt.Sprintf("%s %s", agentsFile, note))
	}
	counts.copied++
	return nil
}

func initSignatureEntry(targetDir string, counts *initCounts) error {
	signPath := filepath.Join(targetDir, retasign.SignFilename)
	if fsutil.FileExists(signPath) {
		ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (exists)", retasign.SignFilename))
		counts.skipped++
		return nil
	}
	if _, err := retasign.WriteSignature(targetDir); err != nil {
		return cli.Wrap(1, err, "writing %s", signPath)
	}
	ui.StatusOK(os.Stdout, retasign.SignFilename)
	counts.copied++
	return nil
}

func printInitNextSteps(targetDir string, converted int) {
	var next []string
	if fsutil.FileExists(filepath.Join(targetDir, ".env.example")) && !fsutil.FileExists(filepath.Join(targetDir, ".env")) {
		next = append(next, "reta init-env      Generate .env from .env.example")
	}
	if agentsFile, agentsTemplate := config.LoadAgents(); agentsFile != "" && agentsTemplate == "" {
		next = append(next, fmt.Sprintf("reta config agents-template <file>  Auto-fill %s on init", agentsFile))
	}
	if !fsutil.FileExists(filepath.Join(targetDir, ".git")) {
		next = append(next, "git init           Initialize a git repository")
	}
	mkPath := filepath.Join(targetDir, "Makefile")
	if fsutil.FileExists(mkPath) {
		if converted > 0 {
			next = append(next, "make help                Verify converted targets and headings")
			if data, err := os.ReadFile(mkPath); err == nil && strings.Contains(string(data), "EDIT_HERE") {
				next = append(next, "grep EDIT_HERE Makefile  Review marked items")
			}
			if fsutil.FileExists(filepath.Join(targetDir, "Makefile.bak")) {
				next = append(next, "rm Makefile.bak          Remove backup once verified")
			}
		} else {
			next = append(next, "make help          List available make targets")
		}
	}
	next = append(next, "rcd                Jump to any project instantly (type 'rcd')")

	fmt.Println("")
	if runtime.GOOS == "windows" {
		ui.PrintDim(os.Stdout, "Tip: reload your PowerShell profile ('. $PROFILE') if 'rcd' is not loaded yet")
	} else if strings.HasSuffix(os.Getenv("SHELL"), "zsh") {
		ui.PrintDim(os.Stdout, "Tip: execute 'source ~/.zshrc' if 'rcd' is not loaded yet")
	} else {
		ui.PrintDim(os.Stdout, "Tip: execute 'source ~/.bashrc' if 'rcd' is not loaded yet")
	}
	ui.NextSteps(next)
}

// Run executes reta init.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldConvert bool
	var shouldUpdate bool
	var isDryRun bool
	var skipBackup bool
	var showHelp bool
	parser.Bool(&shouldConvert, "convert", "")
	parser.Bool(&shouldUpdate, "update", "")
	parser.Bool(&isDryRun, "dry-run", "n")
	parser.Bool(&skipBackup, "no-backup", "")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if shouldConvert && shouldUpdate {
		return cli.Exit(2, "cannot use --convert and --update together")
	}

	targetArg := "."
	if len(pos) == 1 {
		targetArg = pos[0]
	} else if len(pos) > 1 {
		return cli.Exit(1, "unexpected argument: %s", pos[1])
	}

	info, err := os.Stat(targetArg)
	if err != nil || !info.IsDir() {
		return cli.Exit(1, "target directory does not exist: %s", targetArg)
	}
	targetDir := paths.ResolveAbs(targetArg)

	if shouldUpdate {
		return runUpdate(updateOptions{
			targetDir: targetDir,
			dryRun:    isDryRun,
			noBackup:  skipBackup,
		})
	}

	fmt.Println("reta init")
	fmt.Printf("Target: %s\n", targetDir)
	fmt.Println("")

	counts, err := initTemplateEntries(targetDir, shouldConvert, ui.IsInteractiveTTY())
	if err != nil {
		return err
	}
	if err := scaffoldSubsystemsInit(targetDir, &counts); err != nil {
		return err
	}
	if err := initAgentsEntry(targetDir, &counts); err != nil {
		return err
	}
	if err := initSignatureEntry(targetDir, &counts); err != nil {
		return err
	}

	fmt.Println("")
	if counts.converted > 0 {
		fmt.Printf("Done: %d copied, %d converted, %d skipped.\n", counts.copied, counts.converted, counts.skipped)
	} else {
		fmt.Printf("Done: %d copied, %d skipped.\n", counts.copied, counts.skipped)
	}

	search.RegisterDir(targetDir)
	printInitNextSteps(targetDir, counts.converted)
	return nil
}
