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
- [x] Embedded starter project templates (`templates/Makefile`, `templates/.env.example`, `templates/.exportignore`, `templates/.gitignore`, `templates/README.md`)

## Environment Management & Secret Hygiene
- [x] `.env` generation from `.env.example` (`reta init-env`) resolving `GENERATE_SECRET`, `AUTO_HASH` (bcrypt), and interactive prompts (`internal/envfile/init_env.go`, `internal/envfile/common.go`)
- [x] Environment inspection and synchronization (`reta env check|list|diff|sync`) with duplicate-key warnings and value masking (`internal/envfile/env.go`)
- [x] Secret and sensitive-file scanner (`reta check-secrets`) for git-tracked, staged (`--staged`), and working-tree files with inline ignore markers (`internal/secrets/check_secrets.go`)
- [x] Git `pre-commit` hook management (`reta hook install|remove|status`) supporting subdirectories and worktrees (`internal/hook/hook.go`)

## AI Context Export, Code Apply & Clipboard
- [x] AI context Markdown exporter (`reta export`) with `.exportignore` (`# DETAILED`, `# HIDDEN`, `# INCLUDE`) rules, `--code` filtering, `--clean-exports`, and ChatGPT/Gemini/Claude token estimation (`internal/exporter/export.go`)
- [x] Interactive AI patch review, Web Diff UI, background clipboard HUD watcher, and `--undo`/`--redo` integration via `reta-apply` (`internal/apply/apply.go`)
- [x] Reusable prompt store and export clipboard commands (`reta c set|desc|order|list|show|rm|export|exports`) (`internal/clip/clip.go`)
- [x] Cross-platform clipboard text and file-object copy/paste for Linux (`wl-copy`/`xclip`/`xsel`), macOS (`pbcopy`/`pbpaste`/`osascript`), and Windows Win32 API (`internal/clip/clipboard_linux.go`, `internal/clip/clipboard_darwin.go`, `internal/clip/clipboard_windows.go`)

## Configuration, Project Search & Shell Integration
- [x] Persistent configuration management (`reta config`) with validation, load-time sanitization, and `--reset` (`internal/config/config.go`)
- [x] Recursive `.retasign` project discovery, project cache validation, collision disambiguation, and `rcd` jump target storage (`internal/search/search.go`)
- [x] `rcd` shell hook (`reta shell-init`) and command completion scripts (`reta completion`) for Bash, Zsh, and PowerShell (`internal/shell/shell.go`)

## System Utilities, Diagnostics & Lifecycle
- [x] Cross-platform listening port inspector, process killer, and Docker container listing/stopping (`reta port list|kill|docker`) (`internal/port/port.go`, `internal/port/parse.go`, `internal/port/port_linux.go`, `internal/port/port_darwin.go`, `internal/port/port_windows.go`, `internal/port/port_unix.go`)
- [x] Cross-platform cache and system cleanup (`reta clean`) with before/after disk and RAM summaries (`internal/clean/clean.go`, `internal/clean/clean_unix.go`, `internal/clean/clean_linux.go`, `internal/clean/clean_darwin.go`, `internal/clean/clean_windows.go`)
- [x] Installation diagnostics and auto-repair (`reta doctor --fix`) restoring `~/.reta/lib/` assets and checking tools/hooks (`internal/doctor/doctor.go`)
- [x] Self-update (`reta update` via git rebase or SHA-256 verified GitHub release binaries with HUD restart) and uninstaller (`reta uninstall`) (`internal/lifecycle/lifecycle.go`)

## Shared Make Library & Installers
- [x] Shared GNU Make library with Docker Compose, Git, export, secret scan, quality/test targets, override detection, and Windows Git Bash resolution (`lib/base.mk`)
- [x] Docker-aware quality and test runner for `ruff`, `mypy`, and `TEST_CMD` (`lib/check.sh`)
- [x] Zero-dependency Bash assertion and test runner library (`lib/test.sh`)
- [x] Source build installer (`install.sh`) and SHA-256 verified prebuilt release installers (`scripts/install.sh`, `scripts/install.ps1`)

## Testing & CI/CD
- [x] Go unit, simulation, and runtime test suites with shared test fixtures (`cmd/reta/main_test.go`, `internal/*/*_test.go`, `internal/testutil/testutil.go`)
- [x] Bash and PowerShell CLI/runtime integration test suites (`tests/run.sh`, `tests/lib.sh`, `tests/test_*.sh`, `tests/test_windows.ps1`)
- [x] GitHub Actions workflows for cross-platform test suites, tagged multi-architecture binary releases, and interactive debug sessions (`.github/workflows/test.yml`, `.github/workflows/release.yml`, `.github/workflows/debug.yml`)

---

### Phase 1 (MVP / Core)
- [x] Initialize `reta-system` Go module, package structure, and library/CLI integration contract matching `reta-apply`
- [x] Migrate cross-platform `port` drivers (`internal/port/port.go`, `parse.go`, `port_linux.go`, `port_darwin.go`, `port_windows.go`, `port_unix.go`) and Docker container listing/stopping logic into `reta-system`
- [x] Migrate cross-platform `clean` drivers (`internal/clean/clean.go`, `clean_unix.go`, `clean_linux.go`, `clean_darwin.go`, `clean_windows.go`) and before/after disk/RAM metric collectors into `reta-system`
- [x] Replace `internal/port/` and `internal/clean/` in `reta` with thin integration wrappers bridging `reta port ...` and `reta clean ...` via `reta-system`, and wire `cmd/reta/main.go` dispatch (`internal/apply/apply.go` pattern)
- [ ] Initialize standalone `reta-export` repository (matching `reta-apply` library + CLI pattern) and migrate existing `internal/exporter/export.go` baseline (`.exportignore` `# DETAILED`/`# HIDDEN`/`# INCLUDE` rules, `--code`, `--clean-exports`, and ChatGPT/Gemini/Claude token estimation)
- [ ] Replace `internal/exporter/export.go` in `reta` with a thin integration wrapper bridging `reta export` via `reta-export` while preserving `internal/clip/clip.go` (`reta c export|exports`) handoff

### Phase 2 (Enhancements)
- [ ] Implement `.retaexport` profile DSL parser in `reta-export` (replacing `.exportignore`) supporting command section headers and composable filter directives (e.g., client-only, server-only, server-docs-only presets)
- [ ] Add built-in profile commands (`reta export-docs`, `reta export-test` / `reta export-tests`) and dynamic user-defined `reta export-<profile>` routing resolved from `.retaexport` (`cmd/reta/main.go`, `reta-export`)
- [ ] Implement multi-language Repo Map symbol/dependency extractor in `reta-export` collecting project-wide file paths, function/symbol signatures, and import lists
- [ ] Implement file-role summarization and token-optimized Repo Map section formatter integrated into `.retaexport` output
- [ ] Migrate starter export template (`templates/.exportignore` -> `templates/.retaexport`), add `--update` migration support (`internal/projectinit/init.go`), and align `lib/base.mk` export targets

### Tech Debt / Hardening
- [x] Migrate `port` and `clean` Go unit/simulation tests (`internal/port/*_test.go`, `internal/clean/*_test.go`) and OS-specific integration suites (`tests/test_*.sh`, `tests/test_windows.ps1`) to `reta-system` CI workflows
- [ ] Migrate exporter Go unit tests and integration suites to `reta-export` CI workflows and verify end-to-end `reta c export|exports` clipboard pipeline
- [ ] Update `internal/doctor/doctor.go`, `internal/lifecycle/lifecycle.go`, and installers (`install.sh`, `scripts/install.sh`, `scripts/install.ps1`) to validate and maintain `reta-system` and `reta-export` integrations
- [ ] Update `internal/shell/shell.go` completions (`bash`, `zsh`, `powershell`) for `reta port`/`clean` wrapper parity and dynamic `reta export-<profile>` completion