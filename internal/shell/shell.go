package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/cli"
)

var allCommands = []string{
	"init", "init-env", "env", "config", "hook", "update", "uninstall",
	"clean", "search", "c", "copy", "adopt-makefile", "port",
	"apply", "a", "doctor", "completion", "shell-init", "help",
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

// RunCompletion prints shell completions.
func RunCompletion(args []string) error {
	target, isHelpDone, err := parseTargetShell(
		args,
		"Usage: reta completion [bash|zsh|powershell]",
		"Generate shell completion script.",
	)
	if err != nil || isHelpDone {
		return err
	}

	cmdList := strings.Join(allCommands, " ")
	switch target {
	case "bash":
		fmt.Printf(`_reta_completions() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    local cmds="%s"

    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=($(compgen -W "$cmds --version --help -v -h" -- "$cur"))
        return
    fi

    case "${COMP_WORDS[1]}" in
        help)
            [ "$COMP_CWORD" -eq 2 ] && COMPREPLY=($(compgen -W "$cmds" -- "$cur"))
            ;;
        init)
            COMPREPLY=($(compgen -d -W "--convert --update --dry-run -n --no-backup -h --help" -- "$cur"))
            ;;
        init-env)
            case "$prev" in
                -i|--input|-o|--output) COMPREPLY=($(compgen -f -- "$cur")) ;;
                *) COMPREPLY=($(compgen -W "-i --input -o --output -f --force -n --dry-run -h --help" -- "$cur")) ;;
            esac
            ;;
        env)
            if [ "$prev" = "--env" ] || [ "$prev" = "--example" ]; then
                COMPREPLY=($(compgen -f -- "$cur"))
            elif [ "$COMP_CWORD" -eq 2 ]; then
                COMPREPLY=($(compgen -W "check list diff sync --env --example -h --help" -- "$cur"))
            else
                COMPREPLY=($(compgen -W "--show -n --dry-run --env --example -h --help" -- "$cur"))
            fi
            ;;
        config)
            if [ "$COMP_CWORD" -eq 2 ]; then
                COMPREPLY=($(compgen -W "agents-file agents-template editor hints hud hud-browser hud-monitor learn search-depth --reset -h --help" -- "$cur"))
            elif [ "$COMP_CWORD" -eq 3 ]; then
                case "${COMP_WORDS[2]}" in
                    hints|hud|learn) COMPREPLY=($(compgen -W "on off" -- "$cur")) ;;
                    hud-browser) COMPREPLY=($(compgen -W "auto default chrome firefox safari" -- "$cur")) ;;
                    hud-monitor) COMPREPLY=($(compgen -W "-1 0 1" -- "$cur")) ;;
                    editor) COMPREPLY=($(compgen -W "code cursor zed" -- "$cur")) ;;
                    search-depth) COMPREPLY=($(compgen -W "4" -- "$cur")) ;;
                    agents-file) COMPREPLY=($(compgen -W "AGENTS.md" -- "$cur")) ;;
                    agents-template) COMPREPLY=($(compgen -f -- "$cur")) ;;
                esac
            fi
            ;;
        apply|a)
            COMPREPLY=($(compgen -f -W "--undo --redo --stdin --watch -w --watch-fg --watch-stop --watch-status -h --help" -- "$cur"))
            ;;
        clean)
            COMPREPLY=($(compgen -W "-h --help" -- "$cur"))
            ;;
        port)
            [ "$COMP_CWORD" -eq 2 ] && COMPREPLY=($(compgen -W "list kill docker ps help -h --help" -- "$cur"))
            ;;
        hook)
            [ "$COMP_CWORD" -eq 2 ] && COMPREPLY=($(compgen -W "install remove status -h --help" -- "$cur"))
            ;;
        c|copy)
            if [ "$prev" = "-f" ] || [ "$prev" = "--file" ]; then
                COMPREPLY=($(compgen -f -- "$cur"))
            elif [ "$COMP_CWORD" -eq 2 ]; then
                COMPREPLY=($(compgen -W "set desc order list ls show get rm remove delete export exports help -f --file -v --verbose -h --help" -- "$cur"))
            else
                COMPREPLY=($(compgen -f -W "-f --file -d --desc -o --order -v --verbose -t --text --stdin -h --help" -- "$cur"))
            fi
            ;;
        completion|shell-init)
            [ "$COMP_CWORD" -eq 2 ] && COMPREPLY=($(compgen -W "bash zsh powershell -h --help" -- "$cur"))
            ;;
    esac
}
complete -F _reta_completions reta
`, cmdList)

	case "zsh":
		fmt.Printf(`#compdef reta
_reta() {
    local -a cmds
    cmds=(%s)
    _arguments -C \
        '(-h --help)'{-h,--help}'[show help]' \
        '(-v --version)'{-v,--version}'[show version]' \
        '1:command:->cmds' \
        '*::arg:->args'

    case $state in
        cmds) _describe 'command' cmds ;;
        args)
            case "$words[1]" in
                help) _describe 'command' cmds ;;
                init) _arguments '--convert[convert Makefile]' '--update[update managed Makefile block]' '(-n --dry-run)'{-n,--dry-run}'[preview without writing]' '--no-backup[skip Makefile.bak]' '1:directory:_directories' ;;
                env) _values 'env' check list diff sync --show -n --dry-run --env --example ;;
                config) _values 'config' agents-file agents-template editor hints hud hud-browser hud-monitor learn search-depth --reset ;;
                apply|a) _arguments '--undo[revert latest apply]' '--redo[re-apply reverted changes]' '--stdin[read markdown from stdin]' '(-w --watch)'{-w,--watch}'[start background clipboard watcher]' '--watch-fg[run clipboard watcher in foreground]' '--watch-stop[stop background clipboard watcher]' '--watch-status[show clipboard watcher status]' '1:file:_files' ;;
                clean) _values 'clean' -h --help ;;
                port) _values 'port' list kill docker ps help -h --help ;;
                hook) _values 'hook' install remove status ;;
                c|copy) _values 'c' set desc order list ls show get rm remove delete export exports help -f --file -d --desc -o --order -v --verbose -t --text --stdin ;;
                completion|shell-init) _values 'shell' bash zsh powershell ;;
            esac
            ;;
    esac
}
_reta "$@"
`, cmdList)

	case "powershell":
		quoted := make([]string, len(allCommands))
		for i, c := range allCommands {
			quoted[i] = "'" + c + "'"
		}
		joined := strings.Join(quoted, ", ")
		fmt.Printf(`Register-ArgumentCompleter -Native -CommandName reta -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $tokens = @($commandAst.CommandElements | ForEach-Object { $_.Extent.Text })
    $hasTrailingSpace = $commandAst.Extent.EndOffset -lt $cursorPosition
    $argIndex = if ($hasTrailingSpace) { $tokens.Count } else { $tokens.Count - 1 }
    $candidates = @()
    if ($argIndex -le 1) {
        $candidates = @(%s, '--version', '--help', '-v', '-h')
    } else {
        switch ($tokens[1]) {
            'help' { if ($argIndex -eq 2) { $candidates = @(%s) } }
            'port' { if ($argIndex -eq 2) { $candidates = @('list', 'kill', 'docker', 'ps', 'help', '-h', '--help') } }
            'clean' { $candidates = @('-h', '--help') }
            'hook' { if ($argIndex -eq 2) { $candidates = @('install', 'remove', 'status', '-h', '--help') } }
            'env' { if ($argIndex -eq 2) { $candidates = @('check', 'list', 'diff', 'sync', '--env', '--example', '-h', '--help') } else { $candidates = @('--show', '-n', '--dry-run', '--env', '--example', '-h', '--help') } }
            'config' { if ($argIndex -eq 2) { $candidates = @('agents-file', 'agents-template', 'editor', 'hints', 'hud', 'hud-browser', 'hud-monitor', 'learn', 'search-depth', '--reset', '-h', '--help') } }
            { $_ -in 'c', 'copy' } { if ($argIndex -eq 2) { $candidates = @('set', 'desc', 'order', 'list', 'ls', 'show', 'get', 'rm', 'remove', 'delete', 'export', 'exports', 'help', '-f', '--file', '-v', '--verbose', '-h', '--help') } }
            { $_ -in 'completion', 'shell-init' } { if ($argIndex -eq 2) { $candidates = @('bash', 'zsh', 'powershell', '-h', '--help') } }
        }
    }
    $candidates | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`, joined, joined)
	}
	return nil
}
