# reta

> Cross-platform developer toolkit for project scaffolding, secret hygiene, shared Make workflows, and local environment utilities.

[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/platform-Linux%20%7C%20macOS%20%7C%20Windows-lightgrey)
[![Test Suite](https://github.com/eraygdev/reta-toolkit/actions/workflows/test.yml/badge.svg)](https://github.com/eraygdev/reta-toolkit/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/eraygdev/reta-toolkit)](https://github.com/eraygdev/reta-toolkit/releases)

[![Total Downloads](https://img.shields.io/github/downloads/eraygdev/reta-toolkit/total?label=total%20downloads)](https://github.com/eraygdev/reta-toolkit/releases)
[![Linux Downloads](https://img.shields.io/github/downloads/eraygdev/reta-toolkit/latest/reta-linux-amd64?label=linux%20downloads)](https://github.com/eraygdev/reta-toolkit/releases)
[![macOS Downloads](https://img.shields.io/github/downloads/eraygdev/reta-toolkit/latest/reta-darwin-amd64?label=macos%20downloads)](https://github.com/eraygdev/reta-toolkit/releases)
[![Windows Downloads](https://img.shields.io/github/downloads/eraygdev/reta-toolkit/latest/reta-windows-amd64.exe?label=windows%20downloads)](https://github.com/eraygdev/reta-toolkit/releases)
![Views](https://api.visitorbadge.io/api/visitors?path=eraygdev%2Freta-toolkit&label=Views&labelColor=%2324292e&countColor=%230969da&style=flat)

--- 

## Overview

`reta` is a single-binary developer toolkit for **Linux, macOS, and Windows**. Built with `CGO_ENABLED=0` and embedded templates, it handles everyday setup, security checks, AI context workflows, and local system utilities without extra runtime dependencies.

| Command | What it does |
| --- | --- |
| `reta apply` (`reta a`) | Review AI code edits in a local Web Diff UI or clipboard HUD popup, with `--undo` / `--redo`. |
| `make export` | Package source files into AI-ready Markdown with `.retaexport` rules and token estimates. |
| `reta init` | Scaffold project templates, `.retasign`, and shared `base.mk` Make targets in seconds. |
| `reta hook` | Install a git pre-commit hook to block leaked API keys and tracked `.env` files. |
| `reta init-env` / `env` | Generate `.env` secrets (`GENERATE_SECRET`, `AUTO_HASH`) and sync keys with `.env.example`. |
| `reta search` (`rcd`) | Find and jump to any initialized project folder across your machine. |
| `reta port` | Inspect listening ports (`SYSTEM`, `DOCKER`, `USER`) and stop processes or containers safely. |
| `reta clean` | Clear Python, pip, developer, and browser caches with a before/after disk and RAM summary. |
| `reta c` (`reta copy`) | Save reusable prompts or file paths and copy prompts or `exports/` files to the clipboard. |

## Architecture

`cmd/reta` parses CLI commands and routes them to focused packages under `internal/`. `assets.go` embeds `VERSION`, `templates/`, `lib/base.mk`, `lib/test.sh`, and `lib/check.sh` directly into the binary so `init` and `doctor --fix` work anywhere.

```text
[reta CLI / rcd shell hook] ──▶ [cmd/reta dispatcher] ──▶ [internal/* packages]
                                        │
                                        ▼
             [Embedded assets (VERSION, templates/, lib/{base.mk,test.sh,check.sh})]
```

## Features

- **Single cross-platform binary** — embeds `templates/`, `lib/base.mk`, `lib/test.sh`, and `lib/check.sh` inside the Go executable.
- **Project scaffolding & Makefile adoption** — `reta init` copies starter templates (including `.retaexport`) and creates `.retasign`; `reta adopt-makefile` (or `reta init --convert`) migrates existing `Makefile`s to `base.mk` with backups; `reta init --update` updates managed blocks in `Makefile` and `.retaexport`, `.retasign`, and changed agent files.
- **Environment & secret generation** — `reta init-env` resolves `GENERATE_SECRET` (64-char random hex), `AUTO_HASH` (bcrypt), and interactive prompts; `reta env check|list|diff|sync` checks, masks, compares, and syncs keys against `.env.example`.
- **Secret leak protection** — `make check-secrets` and `reta hook install` scan git-tracked, staged, or working-tree files for `.env` files, private keys, and hardcoded API tokens.
- **Shared Make & quality runners** — `lib/base.mk` provides common Docker, Git, export, and quality targets, including `make check` and `make test` powered by `lib/check.sh` (Docker-aware `ruff`, `mypy`, and `TEST_CMD`) and `lib/test.sh`.
- **AI context exporter** — `make export`, `make export-code`, `make export-<name>`, and `make export-c` export source files (`export_<name>.md`) or trees (`tree_<name>.md`) using `.retaexport` rules (`##NEW`, `##NEWTREE`, `##INCLUDE`/`##DETAILED`/`##HIDDEN` with `ALL CODE DOCS TESTS` flags, `##TREE`), token estimates, and clipboard file copy.
- **Interactive AI edit review (`reta apply` / `reta a`)** — reads edits from a file, `--stdin`, or clipboard, opens a local Web Diff UI with clickable editor links, supports a background clipboard HUD watcher (`reta config hud on`), and tracks `--undo` / `--redo` history.
- **Prompt & export clipboard (`reta c` / `reta copy`)** — saves inline text, `--stdin` input, or live file paths with optional descriptions and order numbers, and copies prompts or `exports/` files to the system clipboard.
- **Fast project switching** — `reta search` and the `rcd` shell hook discover `.retasign` projects recursively and jump straight to them.
- **Port & Docker manager** — `reta port list|kill|docker` inspects listening ports across Linux (`ss`/`lsof`), macOS (`lsof`), and Windows (`netstat`/`tasklist`) and stops processes or containers safely.
- **System cleanup & health checks** — `reta clean` removes safe OS and developer caches with before/after stats; `reta doctor --fix` checks PATH, shell hooks, tools, and repairs `~/.reta/lib/{base.mk,test.sh,check.sh}`.

## Tech Stack

| Layer | Technology |
| --- | --- |
| Language | Go 1.26+ |
| Dependencies | `github.com/eraygdev/reta-apply`, `github.com/eraygdev/reta-export`, `github.com/eraygdev/reta-system`, `golang.org/x/crypto`, `golang.org/x/term`, `golang.org/x/sys` |
| Shared Task Runner | GNU Make (`lib/base.mk`) & Bash (`lib/check.sh`, `lib/test.sh`) |
| Shell Integration | Bash, Zsh, PowerShell |
| Testing | Go `testing`, Bash test suite (`tests/run.sh`), PowerShell (`tests/test_windows.ps1`) |
| CI / Releases | GitHub Actions (`test.yml`, `release.yml`) |

## Quick Start

### Prerequisites

- **Prebuilt binary:** No extra runtime needed for core CLI commands (`make` and `bash` are only needed for `base.mk` targets; `git` is needed for `hook` and git-aware `check-secrets`).
- **Build from source:** Go 1.26+ and Git.

### Installation

**Linux & macOS (Prebuilt Binary):**

```bash
curl -fsSL https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.sh | sh
```

**Windows PowerShell (Prebuilt Binary):**

```powershell
irm https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.ps1 | iex
```

**Build from Source:**

```bash
git clone https://github.com/eraygdev/reta-toolkit.git ~/.reta
cd ~/.reta
./install.sh
```

Verify the installation:

```bash
reta doctor
```

## Configuration

Settings are saved in `~/.config/reta/config` and managed with `reta config`.

| Setting / Variable | Description | Default |
| --- | --- | --- |
| `agents-file` | Agent file created by `reta init` (`""` disables) | `AGENTS.md` |
| `agents-template` | Local prompt file copied into `agents-file` on `reta init` | `""` (empty) |
| `editor` | Editor for clickable `reta apply` links (`code`, `cursor`, `zed`) | `code` |
| `hints` | Show or hide `Next steps` output (`on`/`off`) | `on` |
| `hud` | Background clipboard HUD popup (`on`/`off`; starts/stops watcher) | `off` |
| `hud-browser` | HUD browser mode (`auto`, `default`, `chrome`, `firefox`, `safari`) | `auto` |
| `hud-monitor` | Target monitor for HUD (`-1` left, `0` primary, `1` right) | `0` |
| `learn` | Print underlying commands inside `base.mk` targets (`on`/`off`) | `off` |
| `search-depth` | Max folder depth for `reta search` / `rcd` (`>= 1`) | `4` |
| `RETA_HINTS` | Environment override for `hints` (`on`/`off`/`1`/`0`) | unset |
| `RETA_LEARN` | Environment override for `learn` (`on`/`off`/`1`/`0`) | unset |
| `NO_COLOR` | Disable ANSI colors when set | unset |

```bash
reta config                              # Show all settings
reta config agents-file CLAUDE.md        # Rename agent file created by `reta init`
reta config agents-template ~/prompt.md  # Auto-fill agent file from a local prompt
reta config hints off                    # Hide "Next steps" hints
reta config learn on                     # Print underlying commands in make targets
reta config search-depth 6               # Increase search depth for `reta search` / `rcd`
reta config --reset                      # Restore defaults
```

## Usage

### CLI

```bash
reta help          # List all commands by group
reta --version     # Show current version
```

#### Scaffold or Adopt a Project

```bash
mkdir my-new-project && cd my-new-project
reta init          # Copy templates and write .retasign (with template version)
reta init-env      # Generate .env from .env.example
reta hook install  # Optional: install git pre-commit secret scanner
make help          # List shared base.mk targets and project targets
```

Convert or update an existing `Makefile` using `~/.reta/lib/base.mk`:

```bash
reta adopt-makefile             # Convert Makefile in-place (creates Makefile.bak)
reta init --convert             # Copy missing templates and convert Makefile
reta init --update              # Refresh Makefile block, .retaexport block, .retasign, and changed agent file
reta init --update --dry-run    # Preview --update changes without writing files (--no-backup skips Makefile.bak)
```

#### Inspect and Sync Environment Files

```bash
reta env check           # List keys missing or empty in .env
reta env list            # List keys with masked values
reta env list --show     # Show real values
reta env diff            # Compare keys between .env and .env.example
reta env sync            # Append missing keys from .env.example into .env
```

#### Search and Jump Across Projects

```bash
rcd                # Interactive project selector (requires shell-init)
rcd myapp          # Jump directly to a matching project
reta search        # List/select projects directly (--register caches current dir)
```

#### Manage Running Ports & Containers

```bash
reta port list           # List all listening ports (SYSTEM / DOCKER / USER)
reta port list 8000      # Show only port 8000
reta port kill           # Interactive selector
reta port kill 8000      # Stop process or Docker container on port 8000
reta port docker         # List running Docker containers with status and ports
```

#### Review & Apply AI Code Edits

```bash
reta apply                 # Read edits from clipboard and open Web Diff UI
reta a patch.md            # Read edits from a Markdown file
reta apply --stdin         # Read edits from standard input
reta apply --undo          # Revert files modified by the latest apply
reta apply --redo          # Re-apply edits reverted by the latest --undo
reta config hud on         # Enable and start background clipboard HUD watcher
reta config hud off        # Disable and stop clipboard HUD watcher
reta apply --watch         # Start background HUD watcher
reta apply --watch-status  # Show watcher PID, status, and log path
reta apply --watch-stop    # Stop background HUD watcher
reta apply --watch-fg      # Run HUD watcher in the foreground
```

#### Save & Copy Reusable Prompts

```bash
reta c set "test"="Write unit tests for this module"   # Save inline prompt
reta c set review --file ~/prompts/review.md --desc "Code review checklist" --order 1
reta c set notes --stdin                               # Read multi-line prompt from stdin
reta c desc review "Updated description"               # Set or clear ("") description
reta c desc                                            # List names and descriptions only
reta c order review 2                                  # Set (>=1) or clear (0/"") display order
reta c order                                           # List prompts with display priority numbers
reta c test                                            # Copy prompt or live file to clipboard
reta c --file ./notes.md                               # Copy file directly without saving
reta c export                                          # Copy project_export.md as a clipboard file (-t for text)
reta c exports                                         # Copy all files in exports/ as separate clipboard files
reta c                                                 # Interactive prompt selector (-v shows paths)
reta c list                                            # List saved prompts (-v / --verbose for paths)
reta c show test                                       # Print prompt content to stdout
reta c rm test                                         # Delete saved prompt
```

#### Export AI Context, Scan Secrets & System Cleanup

```bash
make export                    # Export source files to exports/project_export.md (requires .retasign)
make clean-export              # Remove old export file and regenerate
make export-c                  # Export source files and copy project_export.md to clipboard
make export-code               # Export source code only (excludes tests and README/docs)
make export-code-c             # Export source code only and copy project_export.md to clipboard
make export SRC=./src DIR=.    # Export ./src to ./project_export.md
make clean-exports             # Delete all files inside exports/ with confirmation
make check-secrets             # Scan repo for tracked .env files and leaked secrets (requires .retasign)
reta clean                     # Safe OS/developer cache cleanup with disk/RAM summary
```

#### Update, Repair & Uninstall

```bash
reta doctor        # Check binary, PATH, shell hooks, and environment tools
reta doctor --fix  # Repair installation links and ~/.reta/lib/{base.mk,test.sh,check.sh}
reta update        # Pull latest changes (git install) or update release binary (--binary/--pull/--local)
reta uninstall     # Remove binary/symlinks and optionally ~/.reta
```

## Project Structure

```text
reta-toolkit/
├── assets.go               # Embedded VERSION, templates/, and lib/ assets
├── cmd/reta/               # CLI entrypoint and command registry
├── internal/
│   ├── adopt/              # Makefile parser and converter (dynamic target matrix)
│   ├── apply/              # CLI wrapper for Web Diff UI, HUD watcher, and undo/redo (via reta-apply)
│   ├── clean/              # CLI wrapper for cross-platform system cleanup (via reta-system)
│   ├── cli/                # Flag parser and exit-code error helpers
│   ├── clip/               # Cross-platform prompt & file clipboard manager (`reta c`)
│   ├── config/             # Persistent settings manager
│   ├── doctor/             # Installation health check and auto-fix
│   ├── envfile/            # init-env and env check/list/diff/sync
│   ├── exporter/           # CLI wrapper for AI context exporter and token estimator (via reta-export)
│   ├── fsutil/             # Shared file, text, and .gitignore helpers
│   ├── hint/               # Makefile target next-step hint reader
│   ├── hook/               # Git pre-commit hook manager
│   ├── lifecycle/          # Self-update and uninstall workflows
│   ├── paths/              # Centralized config, cache, and path helpers
│   ├── port/               # CLI wrapper for port & Docker manager (via reta-system)
│   ├── projectinit/        # Project scaffolding (`reta init`)
│   ├── retasign/           # `.retasign` project signature helpers
│   ├── search/             # Project discovery and jump cache
│   ├── secrets/            # Hardcoded secret and `.env` scanner
│   ├── shell/              # Bash, Zsh, and PowerShell completion & `rcd`
│   ├── testutil/           # Shared test fixtures, stdio capture, and assertion helpers
│   └── ui/                 # Terminal palette, prompts, and hints
├── lib/
│   ├── base.mk             # Shared GNU Make targets
│   ├── check.sh            # Docker-aware quality & test runner (ruff, mypy, TEST_CMD)
│   └── test.sh             # Zero-dependency Bash assertion & test harness
├── scripts/                # Prebuilt release installers (install.sh, install.ps1)
├── templates/              # Embedded project templates
├── tests/                  # Automated integration tests (Bash & PowerShell)
├── go.mod                  # Go module definition
├── install.sh              # Source build installer
├── Makefile                # Project Makefile using base.mk
└── VERSION                 # Semantic version string
```

## Development

Build and reinstall locally after changing source files or embedded `templates/`:

```bash
./install.sh
```

Or build the binary directly:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o reta ./cmd/reta
```

## Testing

Run formatting checks, `go vet`, Go unit tests, and Unix CLI integration suites:

```bash
make check          # Run gofmt check, go vet, and tests/run.sh (Go unit + Bash tests)
make test-go        # Run Go unit tests (verbose, no cache)
make test-v         # Run full test suite with verbose Go output
go test -v ./...    # Run Go unit tests directly
./tests/run.sh      # Build binary and run Go unit + Bash integration tests
```

Run the Windows PowerShell runtime suite:

```powershell
go build -o reta.exe ./cmd/reta
./tests/test_windows.ps1
```

## License

MIT License — see [LICENSE](LICENSE) for details.

## Contact

Open an issue on [GitHub](https://github.com/eraygdev/reta-toolkit/issues).