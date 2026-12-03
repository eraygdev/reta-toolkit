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

// Run executes apply command.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldUndo bool
	var shouldRedo bool
	var useStdin bool
	var useWatch bool
	var useWatchFG bool
	var useWatchStop bool
	var useWatchStatus bool
	var useWatchWorker bool
	var useWatchEnsure bool
	var showHelp bool

	parser.Bool(&shouldUndo, "undo", "")
	parser.Bool(&shouldRedo, "redo", "")
	parser.Bool(&useStdin, "stdin", "")
	parser.Bool(&useWatch, "watch", "w")
	parser.Bool(&useWatchFG, "watch-fg", "")
	parser.Bool(&useWatchStop, "watch-stop", "")
	parser.Bool(&useWatchStatus, "watch-status", "")
	parser.Bool(&useWatchWorker, "watch-worker", "")
	parser.Bool(&useWatchEnsure, "watch-ensure", "")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	watchFlags := 0
	for _, flag := range []bool{useWatch, useWatchFG, useWatchStop, useWatchStatus, useWatchWorker, useWatchEnsure} {
		if flag {
			watchFlags++
		}
	}
	if watchFlags > 1 {
		return cli.Exit(2, "cannot combine multiple --watch* flags")
	}
	if watchFlags == 1 && (shouldUndo || shouldRedo || useStdin || len(pos) > 0) {
		return cli.Exit(2, "cannot combine --watch* with --undo, --redo, --stdin, or FILE")
	}
	if useWatchEnsure {
		if config.HUDEnabled() && !IsWatcherRunning() {
			_, _, _ = StartBackgroundWatch(false)
		}
		return nil
	}
	if useWatchStatus {
		PrintWatchStatus()
		return nil
	}
	if useWatchStop {
		stopped, pid, stopErr := StopBackgroundWatch()
		if stopErr != nil {
			return cli.Wrap(1, stopErr, "stopping watcher")
		}
		if stopped {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Stopped clipboard HUD watcher (PID %d).", pid))
		} else {
			ui.PrintDim(os.Stdout, "Clipboard HUD watcher is not running.")
		}
		if config.HUDEnabled() {
			ui.NextSteps([]string{"reta config hud off   Disable auto-start in new terminals"})
		}
		return nil
	}
	if useWatchFG || useWatchWorker {
		if !config.HUDEnabled() {
			return cli.Exit(1, "HUD clipboard watcher is disabled (enable with: reta config hud on)")
		}
		return RunWatch()
	}
	if useWatch {
		if !config.HUDEnabled() {
			return cli.Exit(1, "HUD clipboard watcher is disabled (enable with: reta config hud on)")
		}
		pid, started, startErr := StartBackgroundWatch(true)
		if startErr != nil {
			return cli.Wrap(1, startErr, "starting background watcher")
		}
		if started {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher started in background (PID %d, monitor: %d)", pid, config.HUDMonitor()))
		} else {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher is already running (PID %d).", pid))
		}
		ui.NextSteps([]string{
			"reta apply --watch-status   Check watcher status and log path",
			"reta apply --watch-stop     Stop the background watcher",
		})
		return nil
	}
	if shouldUndo && shouldRedo {
		return cli.Exit(2, "cannot combine --undo and --redo")
	}
	if (shouldUndo || shouldRedo) && (useStdin || len(pos) > 0) {
		return cli.Exit(2, "cannot combine --undo/--redo with FILE or --stdin")
	}
	if useStdin && len(pos) > 0 {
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

	markdown := ""
	if useStdin {
		raw, readErr := io.ReadAll(os.Stdin)
		if readErr != nil {
			return cli.Wrap(1, readErr, "reading stdin")
		}
		markdown = string(raw)
	} else if len(pos) == 1 {
		filePath := pos[0]
		data, readErr := os.ReadFile(filePath)
		if readErr != nil {
			return cli.Wrap(1, readErr, "reading %s", filePath)
		}
		markdown = string(data)
	} else if len(pos) > 1 {
		return cli.Exit(2, "unexpected argument: %s", pos[1])
	} else {
		if clipText, clipErr := clip.ReadSystemClipboard(); clipErr == nil {
			markdown = clipText
		}
	}

	ui.StatusOK(os.Stdout, "Starting interactive patch session...")
	if config.HUDEnabled() && !IsWatcherRunning() {
		ui.NextSteps([]string{"reta apply --watch   Watch clipboard for AI edits in open terminals"})
	}
	return StartInteractiveUI(root, markdown)
}
