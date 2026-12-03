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
	fmt.Println("  -w, --watch   Watch clipboard for AI edits while a reta project terminal is open")
	fmt.Println("      --undo    Revert files modified by latest apply (Web or HUD)")
	fmt.Println("      --redo    Re-apply files reverted by latest --undo")
	fmt.Println("      --stdin   Read Markdown content from stdin")
	fmt.Println("  -h, --help    Show this help message")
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
	var showHelp bool

	parser.Bool(&shouldUndo, "undo", "")
	parser.Bool(&shouldRedo, "redo", "")
	parser.Bool(&useStdin, "stdin", "")
	parser.Bool(&useWatch, "watch", "w")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if useWatch && (shouldUndo || shouldRedo || useStdin || len(pos) > 0) {
		return cli.Exit(2, "cannot combine --watch with --undo, --redo, --stdin, or FILE")
	}
	if useWatch {
		if !config.HUDEnabled() {
			return cli.Exit(1, "HUD clipboard watcher is disabled (enable with: reta config hud on)")
		}
		return RunWatch()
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
