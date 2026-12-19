package apply

import (
	"fmt"
	"io"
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

const (
	// FlagWatchWorker runs background clipboard watcher.
	FlagWatchWorker = libapply.FlagWatchWorker
	// FlagWatchEnsure starts HUD watcher silently.
	FlagWatchEnsure = libapply.FlagWatchEnsure
)

func buildDeps() libapply.Deps {
	return libapply.Deps{
		ReadClipboard: clip.ReadSystemClipboard,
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
		WorkerArgs:           []string{"apply", FlagWatchWorker},
		NotifyOK: func(msg string) {
			ui.StatusOK(os.Stdout, msg)
		},
		NotifyDim: func(msg string) {
			ui.PrintDim(os.Stdout, msg)
		},
	}
}

// IsWatcherRunning checks active clipboard watcher.
func IsWatcherRunning() bool {
	return libapply.IsWatcherRunningWithDeps(buildDeps())
}

// StartBackgroundWatch launches detached clipboard watcher.
func StartBackgroundWatch(shouldWaitReady bool) (pid int, isStarted bool, err error) {
	return libapply.StartBackgroundWatchWithDeps(shouldWaitReady, buildDeps())
}

// StopBackgroundWatch stops running clipboard watcher.
func StopBackgroundWatch() (isStopped bool, pid int, err error) {
	return libapply.StopBackgroundWatchWithDeps(buildDeps())
}

// PrintWatchStatus prints watcher runtime status.
func PrintWatchStatus() {
	st := libapply.GetWatchStatusWithDeps(buildDeps())
	hudState := "off"
	if st.HUDEnabled {
		hudState = "on"
	}
	if st.IsRunning {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher is running (PID %d, port %d, config hud=%s, monitor=%d)",
			st.PID, st.Port, hudState, st.Monitor))
	} else {
		ui.PrintDim(os.Stdout, fmt.Sprintf("Clipboard HUD watcher is stopped (config hud=%s, monitor=%d)",
			hudState, st.Monitor))
	}
	if st.LogPath != "" {
		ui.PrintDim(os.Stdout, fmt.Sprintf("Log: %s", st.LogPath))
	}
}

type watchFlagOptions struct {
	shouldWatch           bool
	shouldWatchFG         bool
	shouldStopWatch       bool
	shouldShowWatchStatus bool
	isWatchWorker         bool
	shouldEnsureWatch     bool
}

func printHelp() {
	fmt.Println("Usage: reta apply [FILE] [options]")
	fmt.Println("Alias: reta a")
	fmt.Println("")
	fmt.Println("Interactive web diff UI for applying AI code modifications.")
	fmt.Println("Reads from FILE, --stdin, or system clipboard when omitted.")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  -w, --watch          Start background clipboard HUD watcher (requires config hud=on)")
	fmt.Println("      --watch-fg       Run clipboard HUD watcher in the foreground")
	fmt.Println("      --watch-stop     Stop background clipboard HUD watcher")
	fmt.Println("      --watch-status   Show clipboard HUD watcher status and log path")
	fmt.Println("      --undo           Revert files modified by latest apply (Web or HUD)")
	fmt.Println("      --redo           Re-apply files reverted by latest --undo")
	fmt.Println("      --stdin          Read Markdown content from stdin")
	fmt.Println("  -h, --help           Show this help message")
	fmt.Println("")
	fmt.Println("Editor links: reta config editor <code|cursor|zed>")
}

func handleWatchOptions(opts watchFlagOptions, hasNonWatchInput bool) (bool, error) {
	watchCount := 0
	for _, isSet := range []bool{
		opts.shouldWatch, opts.shouldWatchFG, opts.shouldStopWatch,
		opts.shouldShowWatchStatus, opts.isWatchWorker, opts.shouldEnsureWatch,
	} {
		if isSet {
			watchCount++
		}
	}
	if watchCount == 0 {
		return false, nil
	}
	if watchCount > 1 {
		return true, cli.Exit(2, "cannot combine multiple --watch* flags")
	}
	if hasNonWatchInput {
		return true, cli.Exit(2, "cannot combine --watch* with --undo, --redo, --stdin, or FILE")
	}
	deps := buildDeps()
	if opts.shouldEnsureWatch {
		if config.HUDEnabled() && !IsWatcherRunning() {
			if _, _, startErr := StartBackgroundWatch(false); startErr != nil {
				ui.StatusWarn(os.Stderr, fmt.Sprintf("starting background HUD watcher: %v", startErr))
			}
		}
		return true, nil
	}
	if opts.shouldShowWatchStatus {
		PrintWatchStatus()
		return true, nil
	}
	if opts.shouldStopWatch {
		isStopped, pid, stopErr := StopBackgroundWatch()
		if stopErr != nil {
			return true, cli.Wrap(1, stopErr, "stopping watcher")
		}
		if isStopped {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Stopped clipboard HUD watcher (PID %d).", pid))
		} else {
			ui.PrintDim(os.Stdout, "Clipboard HUD watcher is not running.")
		}
		if config.HUDEnabled() {
			ui.NextSteps([]string{"reta config hud off   Disable auto-start in new terminals"})
		}
		return true, nil
	}
	if !config.HUDEnabled() {
		return true, cli.Exit(1, "HUD clipboard watcher is disabled (enable with: reta config hud on)")
	}
	if opts.shouldWatchFG || opts.isWatchWorker {
		return true, libapply.RunWatchWithDeps(deps)
	}
	pid, isStarted, startErr := StartBackgroundWatch(true)
	if startErr != nil {
		return true, cli.Wrap(1, startErr, "starting background watcher")
	}
	if isStarted {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher started in background (PID %d, monitor: %d)", pid, config.HUDMonitor()))
	} else {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher is already running (PID %d).", pid))
	}
	ui.NextSteps([]string{
		"reta apply --watch-status   Check watcher status and log path",
		"reta apply --watch-stop     Stop the background watcher",
	})
	return true, nil
}

func readApplyMarkdown(shouldUseStdin bool, pos []string) (string, error) {
	if shouldUseStdin {
		rawBytes, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", cli.Wrap(1, err, "reading stdin")
		}
		return string(rawBytes), nil
	}
	if len(pos) == 1 {
		fileBytes, err := os.ReadFile(pos[0])
		if err != nil {
			return "", cli.Wrap(1, err, "reading %s", pos[0])
		}
		return string(fileBytes), nil
	}
	if len(pos) > 1 {
		return "", cli.Exit(2, "unexpected argument: %s", pos[1])
	}
	clipText, clipErr := clip.ReadSystemClipboard()
	if clipErr != nil {
		ui.StatusWarn(os.Stderr, fmt.Sprintf("could not read clipboard: %v", clipErr))
		return "", nil
	}
	return clipText, nil
}

// Run executes apply command.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldUndo bool
	var shouldRedo bool
	var shouldUseStdin bool
	var watchOpts watchFlagOptions
	var shouldShowHelp bool

	parser.Bool(&shouldUndo, "undo", "")
	parser.Bool(&shouldRedo, "redo", "")
	parser.Bool(&shouldUseStdin, "stdin", "")
	parser.Bool(&watchOpts.shouldWatch, "watch", "w")
	parser.Bool(&watchOpts.shouldWatchFG, "watch-fg", "")
	parser.Bool(&watchOpts.shouldStopWatch, "watch-stop", "")
	parser.Bool(&watchOpts.shouldShowWatchStatus, "watch-status", "")
	parser.Bool(&watchOpts.isWatchWorker, "watch-worker", "")
	parser.Bool(&watchOpts.shouldEnsureWatch, "watch-ensure", "")
	parser.Bool(&shouldShowHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if shouldShowHelp {
		printHelp()
		return nil
	}

	hasNonWatch := shouldUndo || shouldRedo || shouldUseStdin || len(pos) > 0
	if isHandled, watchErr := handleWatchOptions(watchOpts, hasNonWatch); isHandled {
		return watchErr
	}
	if shouldUndo && shouldRedo {
		return cli.Exit(2, "cannot combine --undo and --redo")
	}
	if (shouldUndo || shouldRedo) && (shouldUseStdin || len(pos) > 0) {
		return cli.Exit(2, "cannot combine --undo/--redo with FILE or --stdin")
	}
	if shouldUseStdin && len(pos) > 0 {
		return cli.Exit(2, "cannot combine --stdin with FILE")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return cli.Wrap(1, err, "resolving working directory")
	}
	root := paths.ResolveAbs(cwd)
	if err := retasign.RequireSignature(root); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	deps := buildDeps()
	if shouldUndo {
		count, undoErr := libapply.UndoLatestWithDeps(root, deps)
		if undoErr != nil {
			return cli.Exit(1, "%s", undoErr.Error())
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("Restored %d file(s) from latest undo backup", count))
		return nil
	}
	if shouldRedo {
		count, redoErr := libapply.RedoLatestWithDeps(root, deps)
		if redoErr != nil {
			return cli.Exit(1, "%s", redoErr.Error())
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("Re-applied %d file(s) from redo history", count))
		return nil
	}

	markdown, readErr := readApplyMarkdown(shouldUseStdin, pos)
	if readErr != nil {
		return readErr
	}
	ui.StatusOK(os.Stdout, "Starting interactive patch session...")
	if config.HUDEnabled() && !IsWatcherRunning() {
		ui.NextSteps([]string{"reta apply --watch   Watch clipboard for AI edits in open terminals"})
	}
	return libapply.StartInteractiveUIWithDeps(root, markdown, deps)
}

func shouldSkipTemplateNotice(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" || arg == FlagWatchWorker || arg == FlagWatchEnsure {
			return true
		}
	}
	return false
}

func setHUDState(val string) {
	switch val {
	case config.SettingOn:
		pid, isStarted, err := StartBackgroundWatch(true)
		if err != nil {
			ui.StatusWarn(os.Stderr, fmt.Sprintf("could not start background HUD watcher: %v", err))
			return
		}
		if isStarted {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher started in background (PID %d)", pid))
		} else {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher is running (PID %d)", pid))
		}
	case config.SettingOff:
		isStopped, pid, err := StopBackgroundWatch()
		if err != nil {
			ui.StatusWarn(os.Stderr, fmt.Sprintf("could not stop HUD watcher: %v", err))
			return
		}
		if isStopped {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Stopped clipboard HUD watcher (PID %d)", pid))
		}
	}
}

func completeApply(_ subsystem.CompletionRequest) []string {
	return []string{
		"--undo", "--redo", "--stdin", "--watch", "-w",
		"--watch-fg", "--watch-stop", "--watch-status",
		"-h", "--help", subsystem.CompleteFilesDirective,
	}
}

func diagnoseApply(ctx subsystem.DoctorContext) []subsystem.Diagnostic {
	if ctx.RetaBin == "" {
		return nil
	}
	if err := subsystem.RunParityProbe(ctx.RetaBin, nil, "apply", "--help"); err != nil {
		return []subsystem.Diagnostic{{
			Section: subsystem.SectionIntegrations,
			Status:  subsystem.StatusFail,
			Message: "apply wrapper parity (reta-apply) failed (run 'reta update --local' or reinstall)",
		}}
	}
	return []subsystem.Diagnostic{{
		Section: subsystem.SectionIntegrations,
		Status:  subsystem.StatusOK,
		Message: "apply wrapper parity (reta-apply)",
	}}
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
		ShouldSkipNotice: shouldSkipTemplateNotice,
		Run: func(inv subsystem.Invocation) error {
			return Run(inv.Args)
		},
		Complete: completeApply,
		Diagnose: diagnoseApply,
		SetHUD:   setHUDState,
	}
}
