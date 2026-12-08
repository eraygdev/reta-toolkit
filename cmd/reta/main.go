package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/adopt"
	"github.com/eraygdev/reta-toolkit/internal/apply"
	"github.com/eraygdev/reta-toolkit/internal/clean"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/doctor"
	"github.com/eraygdev/reta-toolkit/internal/envfile"
	"github.com/eraygdev/reta-toolkit/internal/exporter"
	"github.com/eraygdev/reta-toolkit/internal/hint"
	"github.com/eraygdev/reta-toolkit/internal/hook"
	"github.com/eraygdev/reta-toolkit/internal/lifecycle"
	"github.com/eraygdev/reta-toolkit/internal/port"
	"github.com/eraygdev/reta-toolkit/internal/projectinit"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/search"
	"github.com/eraygdev/reta-toolkit/internal/secrets"
	"github.com/eraygdev/reta-toolkit/internal/shell"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

type command struct {
	Name    string
	Aliases []string
	Desc    string
	Group   string
	Order   int
	Run     func(args []string) error
}

var commands = []command{
	{
		Name:  "init",
		Desc:  "Copy reta project templates into the current directory.",
		Group: "Setup",
		Order: 10,
		Run:   projectinit.Run,
	},
	{
		Name:  "init-env",
		Desc:  "Generate .env from .env.example. Resolves GENERATE_SECRET and AUTO_HASH markers.",
		Group: "Setup",
		Order: 20,
		Run:   envfile.RunInitEnv,
	},
	{
		Name:  "env",
		Desc:  "Inspect .env against .env.example: missing keys, masked values, key diff.",
		Group: "Setup",
		Order: 30,
		Run:   envfile.RunEnv,
	},
	{
		Name:  "config",
		Desc:  "View and change persistent reta settings.",
		Group: "Setup",
		Order: 40,
		Run:   config.Run,
	},
	{
		Name:  "hook",
		Desc:  "Install or remove pre-commit hooks for secret scanning.",
		Group: "Setup",
		Order: 55,
		Run:   hook.Run,
	},
	{
		Name:  "update",
		Desc:  "Pull latest reta changes or update standalone binary.",
		Group: "Setup",
		Order: 90,
		Run:   lifecycle.RunUpdate,
	},
	{
		Name:  "uninstall",
		Desc:  "Uninstall reta: remove binary/symlinks and optionally ~/.reta.",
		Group: "Setup",
		Order: 999,
		Run:   lifecycle.RunUninstall,
	},
	{
		Name:  "clean",
		Desc:  "Safe system cleanup with before/after disk and RAM summary.",
		Group: "Utilities",
		Order: 10,
		Run:   clean.Run,
	},
	{
		Name:  "search",
		Desc:  "Search and jump across all reta projects (use 'rcd' shortcut to jump).",
		Group: "Utilities",
		Order: 25,
		Run:   search.Run,
	},
	{
		Name:  "port",
		Desc:  "List listening ports, or kill a process on a specific port.",
		Group: "Utilities",
		Order: 50,
		Run:   port.Run,
	},
	{
		Name:    "apply",
		Aliases: []string{"a"},
		Desc:    "Interactively review and apply AI code edits.",
		Group:   "Utilities",
		Order:   54,
		Run:     apply.Run,
	},
	{
		Name:    "c",
		Aliases: []string{"copy"},
		Desc:    "Save and copy reusable prompts or file contents to clipboard.",
		Group:   "Utilities",
		Order:   55,
		Run:     clip.Run,
	},
	{
		Name:  "completion",
		Desc:  "Generate shell completion script (bash, zsh, powershell).",
		Group: "Utilities",
		Order: 60,
		Run:   shell.RunCompletion,
	},
	{
		Name:  "shell-init",
		Desc:  "Print shell integration code for 'rcd' project jumping.",
		Group: "Utilities",
		Order: 65,
		Run:   shell.RunShellInit,
	},
	{
		Name:  "doctor",
		Desc:  "Check reta installation health.",
		Group: "Diagnostics",
		Order: 10,
		Run:   doctor.Run,
	},
	{
		Name:  "adopt-makefile",
		Desc:  "Convert an existing Makefile to use ~/.reta/lib/base.mk.",
		Group: "Utilities",
		Order: 40,
		Run:   adopt.Run,
	},
}

const (
	internalEnvVar     = "RETA_INTERNAL"
	internalEnvEnabled = "1"
)

func runTemplateCheck(args []string) error {
	parser := cli.NewParser()
	var shouldShowHelp bool
	parser.Bool(&shouldShowHelp, "help", "h")
	if _, err := parser.Parse(args); err != nil {
		return err
	}
	if shouldShowHelp {
		fmt.Println("Usage: reta template-check")
		fmt.Println("")
		fmt.Println("Print a notice to stderr if the current directory's .retasign template version is outdated.")
		return nil
	}
	retasign.WarnIfOutdated(".")
	return nil
}

func shouldWarnOutdatedTemplate(cmdName string, args []string) bool {
	switch cmdName {
	case "init", "hint", "template-check", "export", "export-context", "check-secrets", "completion", "shell-init", "help":
		return false
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-h" || arg == apply.FlagWatchWorker || arg == apply.FlagWatchEnsure {
			return false
		}
	}
	return true
}

func handleConfigHUDChange(val string) {
	switch val {
	case config.SettingOn:
		pid, isStarted, err := apply.StartBackgroundWatch(true)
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
		isStopped, pid, err := apply.StopBackgroundWatch()
		if err != nil {
			ui.StatusWarn(os.Stderr, fmt.Sprintf("could not stop HUD watcher: %v", err))
			return
		}
		if isStopped {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Stopped clipboard HUD watcher (PID %d)", pid))
		}
	}
}

func restartHUDIfRunning() {
	if !config.HUDEnabled() || !apply.IsWatcherRunning() {
		return
	}
	_, oldPID, stopErr := apply.StopBackgroundWatch()
	if stopErr != nil {
		ui.StatusWarn(os.Stderr, fmt.Sprintf("stopping old HUD watcher (PID %d): %v", oldPID, stopErr))
		return
	}
	newPID, isStarted, startErr := apply.StartBackgroundWatch(true)
	if startErr != nil {
		ui.StatusWarn(os.Stderr, fmt.Sprintf("starting new HUD watcher: %v", startErr))
		return
	}
	if isStarted {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher restarted (old PID %d, new PID %d)", oldPID, newPID))
	}
}

func requireInternalEnv(msg string) {
	if os.Getenv(internalEnvVar) != internalEnvEnabled {
		ui.PrintError(os.Stderr, msg)
		os.Exit(1)
	}
}

func findCommand(name string) *command {
	for i := range commands {
		if commands[i].Name == name {
			return &commands[i]
		}
		for _, alias := range commands[i].Aliases {
			if alias == name {
				return &commands[i]
			}
		}
	}
	return nil
}

func printMainHelp(version string) {
	c := ui.Colors()
	fmt.Println("")
	fmt.Printf("  %s%sreta%s %sv%s%s — personal dev toolkit\n", c.Magenta, c.Bold, c.Reset, c.Dim, version, c.Reset)
	fmt.Printf("  %s────────────────────────────────────────%s\n", c.Dim, c.Reset)
	fmt.Println("")
	fmt.Printf("  %sUsage:%s %sreta%s <command> [args...]\n", c.Dim, c.Reset, c.Bold, c.Reset)
	fmt.Printf("         %sreta%s --version\n", c.Bold, c.Reset)

	groupOrder := map[string]int{}
	idx := 0
	sorted := make([]command, len(commands))
	copy(sorted, commands)
	for _, cmd := range sorted {
		if _, ok := groupOrder[cmd.Group]; !ok {
			idx++
			groupOrder[cmd.Group] = idx
		}
	}

	sort.Slice(sorted, func(i, j int) bool {
		gi, gj := groupOrder[sorted[i].Group], groupOrder[sorted[j].Group]
		if gi != gj {
			return gi < gj
		}
		if sorted[i].Order != sorted[j].Order {
			return sorted[i].Order < sorted[j].Order
		}
		return sorted[i].Name < sorted[j].Name
	})

	prevGroup := ""
	for _, cmd := range sorted {
		if cmd.Group != prevGroup {
			fmt.Println("")
			fmt.Printf("  %s%s%s\n", c.Yellow, cmd.Group, c.Reset)
			prevGroup = cmd.Group
		}
		fmt.Printf("  %s%-15s%s %s\n", c.Cyan, cmd.Name, c.Reset, cmd.Desc)
	}

	fmt.Println("")
	fmt.Printf("  %sRun 'reta <command>' to execute.%s\n", c.Dim, c.Reset)
	fmt.Println("")
}

func handleExit(err error) {
	if err == nil {
		os.Exit(0)
	}
	var exitErr *cli.ExitError
	if errors.As(err, &exitErr) {
		if exitErr.Message != "" {
			ui.PrintError(os.Stderr, exitErr.Message)
		}
		os.Exit(exitErr.Code)
	}
	ui.PrintError(os.Stderr, err.Error())
	os.Exit(1)
}

func main() {
	version := strings.TrimSpace(reta.VersionRaw)
	if version == "" {
		version = "unknown"
	}

	args := os.Args[1:]
	if len(args) == 0 {
		printMainHelp(version)
		os.Exit(0)
	}

	cmdName := args[0]
	rest := args[1:]

	if cmdName == "help" && len(rest) > 0 && rest[0] != "" {
		if cmd := findCommand(rest[0]); cmd != nil {
			handleExit(cmd.Run([]string{"--help"}))
		}
		fmt.Printf("reta: unknown command '%s'\n", rest[0])
		fmt.Println("Try: reta help")
		os.Exit(1)
	}

	switch cmdName {
	case "help", "--help", "-h", "":
		printMainHelp(version)
		os.Exit(0)
	case "--version", "-v":
		fmt.Println(version)
		os.Exit(0)
	}

	switch cmdName {
	case "export", "export-context":
		requireInternalEnv("'reta export' cannot be run directly. Use 'make export' in a reta project instead.")
		handleExit(exporter.Run(rest))
	case "check-secrets":
		requireInternalEnv("'reta check-secrets' cannot be run directly. Use 'make check-secrets' (or 'reta hook install') instead.")
		handleExit(secrets.Run(rest))
	case "hint":
		requireInternalEnv("'reta hint' is an internal command managed by Makefile.")
		handleExit(hint.Run(rest))
	case "template-check":
		requireInternalEnv("'reta template-check' is an internal command managed by Makefile.")
		handleExit(runTemplateCheck(rest))
	}

	if shouldWarnOutdatedTemplate(cmdName, rest) {
		retasign.WarnIfOutdated(".")
	}

	if cmd := findCommand(cmdName); cmd != nil {
		err := cmd.Run(rest)
		if err == nil {
			switch cmdName {
			case "config":
				if len(rest) >= 2 && rest[0] == "hud" {
					handleConfigHUDChange(rest[1])
				} else if len(rest) == 1 && rest[0] == "--reset" {
					handleConfigHUDChange(config.SettingOff)
				}
			case "update":
				restartHUDIfRunning()
			}
		}
		handleExit(err)
	}

	fmt.Printf("reta: unknown command '%s'\n", cmdName)
	fmt.Println("Try: reta help")
	os.Exit(1)
}
