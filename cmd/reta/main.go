package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/adopt"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/doctor"
	"github.com/eraygdev/reta-toolkit/internal/envfile"
	"github.com/eraygdev/reta-toolkit/internal/hint"
	"github.com/eraygdev/reta-toolkit/internal/hook"
	"github.com/eraygdev/reta-toolkit/internal/lifecycle"
	"github.com/eraygdev/reta-toolkit/internal/modules"
	"github.com/eraygdev/reta-toolkit/internal/projectinit"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/search"
	"github.com/eraygdev/reta-toolkit/internal/secrets"
	"github.com/eraygdev/reta-toolkit/internal/shell"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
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
		Name:  "search",
		Desc:  "Search and jump across all reta projects (use 'rcd' shortcut to jump).",
		Group: "Utilities",
		Order: 25,
		Run:   search.Run,
	},
	{
		Name:  "adopt-makefile",
		Desc:  "Convert an existing Makefile to use ~/.reta/lib/base.mk.",
		Group: "Utilities",
		Order: 40,
		Run:   adopt.Run,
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
	case "init", "hint", "template-check", "check-secrets", "completion", "shell-init", "help", "__complete":
		return false
	}
	if hasHelpFlag(args) {
		return false
	}
	if desc, ok := modules.Match(cmdName); ok {
		if desc.InternalOnly {
			return false
		}
		if desc.ShouldSkipNotice != nil && desc.ShouldSkipNotice(args) {
			return false
		}
	}
	return true
}

func hasFlagBeforeDoubleDash(args []string, flags ...string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		for _, f := range flags {
			if arg == f {
				return true
			}
		}
	}
	return false
}

func hasHelpFlag(args []string) bool {
	return hasFlagBeforeDoubleDash(args, "--help", "-h")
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

func dispatchSubsystemHelp(name string) (bool, error) {
	desc, ok := modules.Match(name)
	if !ok {
		return false, nil
	}
	if desc.InternalOnly {
		requireInternalEnv(desc.InternalErrorMsg)
	}
	return true, desc.Run(subsystem.Invocation{Command: name, Args: []string{"--help"}})
}

func printMainHelp(version string) {
	c := ui.Colors()
	fmt.Println("")
	fmt.Printf("  %s%sreta%s %sv%s%s — personal dev toolkit\n", c.Magenta, c.Bold, c.Reset, c.Dim, version, c.Reset)
	fmt.Printf("  %s────────────────────────────────────────%s\n", c.Dim, c.Reset)
	fmt.Println("")
	fmt.Printf("  %sUsage:%s %sreta%s <command> [args...]\n", c.Dim, c.Reset, c.Bold, c.Reset)
	fmt.Printf("         %sreta%s --version\n", c.Bold, c.Reset)

	type helpEntry struct {
		Name  string
		Desc  string
		Group string
		Order int
	}

	groupOrder := map[string]int{
		"Setup":       1,
		"Utilities":   2,
		"Diagnostics": 3,
	}

	entries := make([]helpEntry, 0, len(commands)+len(modules.Visible()))
	for _, cmd := range commands {
		entries = append(entries, helpEntry{Name: cmd.Name, Desc: cmd.Desc, Group: cmd.Group, Order: cmd.Order})
	}
	for _, desc := range modules.Visible() {
		entries = append(entries, helpEntry{Name: desc.Name, Desc: desc.Desc, Group: desc.Group, Order: desc.Order})
	}

	idx := len(groupOrder)
	for _, e := range entries {
		if _, ok := groupOrder[e.Group]; !ok {
			idx++
			groupOrder[e.Group] = idx
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		gi, gj := groupOrder[entries[i].Group], groupOrder[entries[j].Group]
		if gi != gj {
			return gi < gj
		}
		if entries[i].Order != entries[j].Order {
			return entries[i].Order < entries[j].Order
		}
		return entries[i].Name < entries[j].Name
	})

	prevGroup := ""
	for _, entry := range entries {
		if entry.Group != prevGroup {
			fmt.Println("")
			fmt.Printf("  %s%s%s\n", c.Yellow, entry.Group, c.Reset)
			prevGroup = entry.Group
		}
		fmt.Printf("  %s%-15s%s %s\n", c.Cyan, entry.Name, c.Reset, entry.Desc)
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
		if handled, err := dispatchSubsystemHelp(rest[0]); handled {
			handleExit(err)
		}
		ui.PrintCommandError(os.Stderr, fmt.Sprintf("unknown command '%s'", rest[0]), "Try: reta help")
		os.Exit(1)
	}

	switch cmdName {
	case "help", "--help", "-h", "":
		printMainHelp(version)
		os.Exit(0)
	case "--version", "-v":
		fmt.Println(version)
		os.Exit(0)
	case "__complete":
		handleExit(shell.RunComplete(rest))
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

	if desc, ok := modules.Match(cmdName); ok {
		if desc.InternalOnly {
			requireInternalEnv(desc.InternalErrorMsg)
		}
		handleExit(desc.Run(subsystem.Invocation{Command: cmdName, Args: rest}))
	}

	if cmd := findCommand(cmdName); cmd != nil {
		err := cmd.Run(rest)
		if err == nil && cmdName == "config" && !hasHelpFlag(rest) {
			if hasFlagBeforeDoubleDash(rest, "--reset") {
				modules.ApplyHUDSetting(config.SettingOff)
			} else if len(rest) >= 2 && rest[0] == "hud" {
				modules.ApplyHUDSetting(rest[1])
			}
		}
		handleExit(err)
	}

	ui.PrintCommandError(os.Stderr, fmt.Sprintf("unknown command '%s'", cmdName), "Try: reta help")
	os.Exit(1)
}
