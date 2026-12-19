# Project Roadmap

## CLI & Core Infrastructure
- [x] Command dispatcher, alias routing, `RETA_INTERNAL=1` gating, outdated template checks, and HUD watcher config hooks (`cmd/reta/main.go`)
- [x] Embedded `VERSION`, `templates/`, `lib/base.mk`, `lib/test.sh`, and `lib/check.sh` assets (`assets.go`)
- [x] POSIX/GNU flag parser supporting bool, string, repeatable string-slice flags, `--` separator, and typed exit errors (`internal/cli/cli.go`)
- [x] Centralized config, cache, binary, and completion path helpers with tilde expansion and OS-aware path checks (`internal/paths/paths.go`)
- [x] File, text normalization (BOM/CRLF), binary detection, atomic file writes, git repository helpers, and language detection (`internal/fsutil/fsutil.go`, `internal/fsutil/git.go`, `internal/fsutil/lang.go`)
- [x] Terminal ANSI palette (`NO_COLOR`/`FORCE_COLOR`), status printers, dry-run formatting, hint gating, interactive prompts, and Windows UTF-8/VT console setup (`internal/ui/ui.go`, `internal/ui/console_windows.go`)

## Project Scaffolding, Signatures & Makefile Adoption
- [x] `.retasign` project signature generation, template version tracking, semver comparison, and outdated template notices (`internal/retasign/retasign.go`)
- [x] Project scaffolding (`reta init`), existing Makefile conversion (`--convert`), and incremental updates (`--update`) with dry-run and agent file confirmation (`internal/projectinit/init.go`)
- [x] Existing Makefile migration (`reta adopt-makefile`) with target collision detection, description extraction, `EDIT_HERE` markers, dynamic `BASE_MATRIX`, and managed block upgrades (`internal/adopt/adopt.go`)
- [x] Makefile `# Next` target hint parser and printer (`internal/hint/hint.go`)
- [x] Embedded starter project templates (`templates/Makefile`, `templates/.env.example`, `templates/.gitignore`, `templates/README.md`)

## Environment Management & Secret Hygiene
- [x] `.env` generation from `.env.example` (`reta init-env`) resolving `GENERATE_SECRET`, `AUTO_HASH` (bcrypt), and interactive prompts (`internal/envfile/init_env.go`, `internal/envfile/common.go`)
- [x] Environment inspection and synchronization (`reta env check|list|diff|sync`) with duplicate-key warnings and value masking (`internal/envfile/env.go`)
- [x] Secret and sensitive-file scanner (`reta check-secrets`) for git-tracked, staged (`--staged`), and working-tree files with inline ignore markers (`internal/secrets/check_secrets.go`)
- [x] Git `pre-commit` hook management (`reta hook install|remove|status`) supporting subdirectories and worktrees (`internal/hook/hook.go`)

## AI Context Export, Code Apply & Clipboard (Host Integrations)
- [x] AI context export integration (`reta export`) thin wrapper delegating to `reta-export` library contract (`internal/exporter/export.go`)
- [x] Interactive AI patch review, Web Diff UI, background clipboard HUD watcher, and undo/redo integration via `reta-apply` (`internal/apply/apply.go`)
- [x] Reusable prompt store and export clipboard commands (`reta c set|desc|order|list|show|rm|export|exports`) consuming exporter handoff contract (`internal/clip/clip.go`)
- [x] Cross-platform clipboard text and file-object copy/paste for Linux (`wl-copy`/`xclip`/`xsel`), macOS (`pbcopy`/`pbpaste`/`osascript`), and Windows Win32 API (`internal/clip/clipboard_linux.go`, `internal/clip/clipboard_darwin.go`, `internal/clip/clipboard_windows.go`)

## Configuration, Project Search & Shell Integration
- [x] Persistent configuration management (`reta config`) with validation, load-time sanitization, and `--reset` (`internal/config/config.go`)
- [x] Recursive `.retasign` project discovery, project cache validation, collision disambiguation, and `rcd` jump target storage (`internal/search/search.go`)
- [x] `rcd` shell hook (`reta shell-init`) and command completion scripts (`reta completion`) for Bash, Zsh, and PowerShell (`internal/shell/shell.go`)

## System Utilities, Diagnostics & Lifecycle
- [x] Listening port inspector, process killer, and Docker manager (`reta port ...`) thin integration wrapper via `reta-system` (`internal/port/port.go`)
- [x] System and cache cleanup utility (`reta clean ...`) thin integration wrapper via `reta-system` (`internal/clean/clean.go`)
- [x] Installation diagnostics and auto-repair (`reta doctor --fix`) restoring `~/.reta/lib/` assets and checking tools/hooks (`internal/doctor/doctor.go`)
- [x] Self-update (`reta update` via git rebase or SHA-256 verified GitHub release binaries with HUD restart) and uninstaller (`reta uninstall`) (`internal/lifecycle/lifecycle.go`)

## Shared Make Library & Installers
- [x] Shared GNU Make library with Docker Compose, Git, generic export passthroughs, secret scan, quality/test targets, override detection, and Windows Git Bash resolution (`lib/base.mk`)
- [x] Docker-aware quality and test runner for `ruff`, `mypy`, and `TEST_CMD` (`lib/check.sh`)
- [x] Zero-dependency Bash assertion and test runner library (`lib/test.sh`)
- [x] Source build installer (`install.sh`) and SHA-256 verified prebuilt release installers (`scripts/install.sh`, `scripts/install.ps1`)

## Testing & CI/CD
- [x] Go unit, simulation, and runtime test suites with shared test fixtures (`cmd/reta/main_test.go`, `internal/*/*_test.go`, `internal/testutil/testutil.go`)
- [x] Bash and PowerShell CLI/runtime integration test suites (`tests/run.sh`, `tests/lib.sh`, `tests/test_*.sh`, `tests/test_windows.ps1`)
- [x] GitHub Actions workflows for cross-platform test suites, tagged multi-architecture binary releases, and interactive debug sessions (`.github/workflows/test.yml`, `.github/workflows/release.yml`, `.github/workflows/debug.yml`)

---

### Phase 1 (MVP / Core Subsystem Decoupling)
- [x] Initialize standalone modules (`reta-apply`, `reta-export`, `reta-system`) with shared integration contracts
- [x] Replace internal port inspection and clean implementations in `reta` with thin wrappers delegating to `reta-system`
- [x] Replace internal export implementation in `reta` with a thin wrapper delegating to `reta-export`
- [x] Maintain clipboard pipeline integrity (`reta c export|exports`) through clean library API handoff contracts

### Phase 2 (Zero-Knowledge Subsystem Protocol)
- [x] Implement opaque CLI dispatch for `export` / `export-*` forwarding raw arguments, clipboard handoff (`CopyFile`), and exit codes to `reta-export`
- [x] Extend opaque CLI dispatch in `cmd/reta/main.go` for `apply` (`reta-apply`)
- [ ] Extend opaque CLI dispatch in `cmd/reta/main.go` for remaining subsystem namespaces (`port`, `clean`)
- [x] Remove hardcoded `templates/.exportignore` from `reta` and delegate `.retaexport` v3 scaffolding (`##NEW`, `##NEWTREE`, `##INCLUDE`/`##DETAILED`/`##HIDDEN`/`##TREE`) and managed-block `--update` migrations to `reta-export`
- [ ] Extend pluggable scaffolding protocol for remaining subsystems (`reta-system` / `reta-apply`)
- [x] Add generic Makefile passthroughs in `lib/base.mk` (`export:`, `export-%:`, `port:`, `clean:`, `clean-%:`) delegating to `reta` CLI without hardcoding export profiles or output filenames

### Tech Debt / Hardening
- [x] Update `internal/doctor/doctor.go`, `internal/lifecycle/lifecycle.go`, and installers (`install.sh`, `scripts/install.sh`, `scripts/install.ps1`) to support standalone sibling module builds via `go.mod` `replace` directives
- [x] Delegate `export` / `export-*` completion requests and diagnostic checks in `internal/exporter/export.go` directly to `reta-export` hooks (`Complete`, `Diagnose`)
- [x] Delegate completion, diagnostics, notice skip, and HUD lifecycle hooks for `apply` directly to `reta-apply`
- [ ] Delegate completion and module-specific diagnostics for remaining subsystems (`port`, `clean`) directly to subsystem hooks