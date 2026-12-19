package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/modules"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
)

var coreCommandNames = []string{
	"init", "init-env", "env", "config", "hook", "update", "uninstall",
	"search", "c", "copy", "adopt-makefile", "doctor", "completion", "shell-init", "help",
}

func topLevelCommands() []string {
	visible := modules.Visible()
	cmds := make([]string, 0, len(coreCommandNames)+len(visible)*2)
	cmds = append(cmds, coreCommandNames...)
	for _, desc := range visible {
		cmds = append(cmds, desc.Name)
		cmds = append(cmds, desc.Aliases...)
	}
	return cmds
}

func detectShell() string {
	if runtime.GOOS == "windows" {
		return "powershell"
	}
	sh := filepath.Base(os.Getenv("SHELL"))
	if sh == "zsh" {
		return "zsh"
	}
	return "bash"
}

func parseTargetShell(args []string, usage, summary string) (string, bool, error) {
	parser := cli.NewParser()
	var shouldShowHelp bool
	parser.Bool(&shouldShowHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return "", false, err
	}
	if shouldShowHelp {
		fmt.Println(usage)
		fmt.Println("")
		fmt.Println(summary)
		return "", true, nil
	}

	target := ""
	if len(pos) == 1 {
		switch pos[0] {
		case "bash", "zsh", "powershell":
			target = pos[0]
		default:
			return "", false, cli.Exit(2, "unsupported shell '%s' (choose bash, zsh, powershell).", pos[0])
		}
	} else if len(pos) > 1 {
		return "", false, cli.Exit(2, "unexpected argument: %s", pos[1])
	}

	if target == "" {
		target = detectShell()
	}
	return target, false, nil
}

func completeCoreCommand(cmdName string, req subsystem.CompletionRequest) []string {
	switch cmdName {
	case "help":
		if req.ArgIndex == 2 {
			return topLevelCommands()
		}
	case "init":
		return []string{"--convert", "--update", "--dry-run", "-n", "--no-backup", "-h", "--help", subsystem.CompleteDirsDirective}
	case "init-env":
		switch req.Prev {
		case "-i", "--input", "-o", "--output":
			return []string{subsystem.CompleteFilesDirective}
		}
		return []string{"-i", "--input", "-o", "--output", "-f", "--force", "-n", "--dry-run", "-h", "--help"}
	case "env":
		if req.Prev == "--env" || req.Prev == "--example" {
			return []string{subsystem.CompleteFilesDirective}
		}
		if req.ArgIndex == 2 {
			return []string{"check", "list", "diff", "sync", "--env", "--example", "-h", "--help"}
		}
		return []string{"--show", "-n", "--dry-run", "--env", "--example", "-h", "--help"}
	case "config":
		if req.ArgIndex == 2 {
			return []string{"agents-file", "agents-template", "editor", "hints", "hud", "hud-browser", "hud-monitor", "learn", "search-depth", "--reset", "-h", "--help"}
		}
		if req.ArgIndex == 3 && len(req.Words) > 0 {
			switch req.Words[0] {
			case "hints", "hud", "learn":
				return []string{"on", "off"}
			case "hud-browser":
				return []string{"auto", "default", "chrome", "firefox", "safari"}
			case "hud-monitor":
				return []string{"-1", "0", "1"}
			case "editor":
				return []string{"code", "cursor", "zed"}
			case "search-depth":
				return []string{"4"}
			case "agents-file":
				return []string{"AGENTS.md"}
			case "agents-template":
				return []string{subsystem.CompleteFilesDirective}
			}
		}
	case "hook":
		if req.ArgIndex == 2 {
			return []string{"install", "remove", "status", "-h", "--help"}
		}
	case "c", "copy":
		if req.Prev == "-f" || req.Prev == "--file" {
			return []string{subsystem.CompleteFilesDirective}
		}
		if req.ArgIndex == 2 {
			return []string{"set", "desc", "order", "list", "ls", "show", "get", "rm", "remove", "delete", "export", "exports", "help", "-f", "--file", "-v", "--verbose", "-h", "--help"}
		}
		return []string{"-f", "--file", "-d", "--desc", "-o", "--order", "-v", "--verbose", "-t", "--text", "--stdin", "-h", "--help", subsystem.CompleteFilesDirective}
	case "completion", "shell-init":
		if req.ArgIndex == 2 {
			return []string{"bash", "zsh", "powershell", "-h", "--help"}
		}
	case "adopt-makefile":
		return []string{"-n", "--dry-run", "--no-backup", "--no-hints", "--summary-only", "-h", "--help", subsystem.CompleteFilesDirective}
	case "search":
		return []string{"--register", "-h", "--help"}
	case "doctor":
		return []string{"--fix", "-h", "--help"}
	case "update":
		return []string{"--binary", "--pull", "--local", "--install", "-h", "--help"}
	case "uninstall":
		return []string{"--keep", "--keep-source", "-y", "--yes", "-h", "--help"}
	}
	return nil
}

// ComputeCompletions resolves completion candidates.
func ComputeCompletions(args []string) []string {
	if len(args) < 2 {
		return nil
	}
	shellName := args[0]
	argIndex, err := strconv.Atoi(args[1])
	if err != nil || argIndex < 1 {
		return nil
	}

	words := args[2:]
	cur := ""
	if argIndex-1 < len(words) {
		cur = words[argIndex-1]
	}
	prev := ""
	if argIndex >= 2 && argIndex-2 < len(words) {
		prev = words[argIndex-2]
	}

	var raw []string
	if argIndex <= 1 || len(words) == 0 {
		raw = append(topLevelCommands(), "--version", "--help", "-v", "-h")
	} else {
		cmdName := words[0]
		req := subsystem.CompletionRequest{
			Shell:    shellName,
			Words:    words[1:],
			Current:  cur,
			Prev:     prev,
			ArgIndex: argIndex,
		}
		if desc, ok := modules.Match(cmdName); ok && desc.Complete != nil {
			raw = desc.Complete(req)
		} else {
			raw = completeCoreCommand(cmdName, req)
		}
	}

	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if item == subsystem.CompleteFilesDirective || item == subsystem.CompleteDirsDirective {
			out = append(out, item)
			continue
		}
		if strings.HasPrefix(item, cur) {
			out = append(out, item)
		}
	}
	return out
}

// RunComplete prints dynamic completion candidates.
func RunComplete(args []string) error {
	for _, item := range ComputeCompletions(args) {
		fmt.Println(item)
	}
	return nil
}

// RunShellInit prints rcd hook.
func RunShellInit(args []string) error {
	target, isHelpDone, err := parseTargetShell(
		args,
		"Usage: reta shell-init [bash|zsh|powershell]",
		"Print shell integration code for 'rcd' project jumping.",
	)
	if err != nil || isHelpDone {
		return err
	}

	switch target {
	case "powershell":
		fmt.Print(`function rcd {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Query)
    $userHome = if ($env:USERPROFILE) { $env:USERPROFILE } elseif ($env:HOME) { $env:HOME } else { $HOME }
    $jumpFile = Join-Path $userHome ".cache\reta\last_path"
    if (Test-Path $jumpFile) { Remove-Item $jumpFile -Force }
    & reta search @Query
    if ($LASTEXITCODE -ne 0) { return }
    if (Test-Path $jumpFile) {
        $target = (Get-Content $jumpFile -Raw).Trim()
        Remove-Item $jumpFile -Force
        if ($target -and (Test-Path $target -PathType Container)) {
            Set-Location $target
        }
    }
}
if (-not $global:_retaOrigPrompt) {
    $global:_retaOrigPrompt = $function:prompt
    function global:prompt {
        $userHome = if ($env:USERPROFILE) { $env:USERPROFILE } elseif ($env:HOME) { $env:HOME } else { $HOME }
        $cacheDir = Join-Path $userHome ".cache\reta"
        if (Test-Path (Join-Path $cacheDir "watch.json")) {
            $termDir = Join-Path $cacheDir "terminals"
            if (-not (Test-Path $termDir)) { New-Item -ItemType Directory -Force -Path $termDir | Out-Null }
            Set-Content -Path (Join-Path $termDir "$PID.cwd") -Value (Get-Location).Path -NoNewline -ErrorAction SilentlyContinue
        }
        if ($global:_retaOrigPrompt) { & $global:_retaOrigPrompt } else { "PS $($executionContext.SessionState.Path.CurrentLocation)> " }
    }
}
if (Get-Command reta -ErrorAction SilentlyContinue) { & reta apply --watch-ensure 2>$null | Out-Null }
`)
	default:
		fmt.Print(`rcd() {
    if ! command -v reta >/dev/null 2>&1; then
        printf "❌ [reta] reta toolkit is not installed.\n" >&2
        return 1
    fi
    local jump_file="$HOME/.cache/reta/last_path"
    rm -f "$jump_file"
    reta search "$@" || return $?
    if [ -f "$jump_file" ]; then
        local target
        target="$(cat "$jump_file")"
        rm -f "$jump_file"
        if [ -n "$target" ] && [ -d "$target" ]; then
            cd "$target" || return $?
        fi
    fi
}
command -v reta >/dev/null 2>&1 && reta apply --watch-ensure >/dev/null 2>&1 || true
`)
	}
	return nil
}

// RunCompletion prints dynamic shell completions.
func RunCompletion(args []string) error {
	target, isHelpDone, err := parseTargetShell(
		args,
		"Usage: reta completion [bash|zsh|powershell]",
		"Generate shell completion script.",
	)
	if err != nil || isHelpDone {
		return err
	}

	switch target {
	case "bash":
		fmt.Print(`_reta_completions() {
    local cur line want_files=0 want_dirs=0
    local -a words=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    while IFS= read -r line; do
        case "$line" in
            __files__) want_files=1 ;;
            __dirs__) want_dirs=1 ;;
            "") ;;
            *) words+=("$line") ;;
        esac
    done < <(reta __complete bash "$COMP_CWORD" "${COMP_WORDS[@]:1}" 2>/dev/null)

    COMPREPLY=()
    if [ "${#words[@]}" -gt 0 ]; then
        COMPREPLY=($(compgen -W "${words[*]}" -- "$cur"))
    fi
    if [ "$want_dirs" -eq 1 ]; then
        COMPREPLY+=($(compgen -d -- "$cur"))
    fi
    if [ "$want_files" -eq 1 ]; then
        COMPREPLY+=($(compgen -f -- "$cur"))
    fi
}
complete -F _reta_completions reta
`)

	case "zsh":
		fmt.Print(`#compdef reta
_reta() {
    local -a raw_lines cands
    local line want_files=0 want_dirs=0
    local idx=$(( CURRENT - 1 ))
    raw_lines=("${(@f)$(reta __complete zsh "$idx" "${(@)words[2,-1]}" 2>/dev/null)}")
    for line in "${raw_lines[@]}"; do
        case "$line" in
            __files__) want_files=1 ;;
            __dirs__) want_dirs=1 ;;
            "") ;;
            *) cands+=("$line") ;;
        esac
    done
    (( ${#cands} > 0 )) && compadd -a cands
    (( want_dirs )) && _directories
    (( want_files )) && _files
}
_reta "$@"
`)

	case "powershell":
		fmt.Print(`Register-ArgumentCompleter -Native -CommandName reta -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $tokens = @($commandAst.CommandElements | ForEach-Object { $_.Extent.Text })
    $hasTrailingSpace = $commandAst.Extent.EndOffset -lt $cursorPosition
    $argIndex = if ($hasTrailingSpace) { $tokens.Count } else { $tokens.Count - 1 }
    $rest = if ($tokens.Count -gt 1) { @($tokens[1..($tokens.Count - 1)]) } else { @() }
    if ($hasTrailingSpace) { $rest += '' }
    $lines = @(& reta __complete powershell $argIndex @rest 2>$null)
    $lines | Where-Object { $_ -and $_ -notin '__files__', '__dirs__' -and $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`)
	}
	return nil
}
