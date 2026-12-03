package apply

import (
	"fmt"
	"io"
	"os"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	// FlagWatchWorker runs background clipboard watcher.
	FlagWatchWorker = "--watch-worker"
	// FlagWatchEnsure starts HUD watcher silently.
	FlagWatchEnsure = "--watch-ensure"
)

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
		return true, RunWatch()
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

	if shouldUndo {
		count, undoErr := UndoLatest(root)
		if undoErr != nil {
			return cli.Exit(1, "%s", undoErr.Error())
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("Restored %d file(s) from latest undo backup", count))
		return nil
	}
	if shouldRedo {
		count, redoErr := RedoLatest(root)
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
	return StartInteractiveUI(root, markdown)
}
