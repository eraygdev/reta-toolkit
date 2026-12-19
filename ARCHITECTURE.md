# Architecture Documentation — `reta` (`reta-toolkit`)

## 1. System Overview & Tech Stack

`reta` is a cross-platform (`Linux`, `macOS`, `Windows`), single-binary developer toolkit built with `CGO_ENABLED=0`. It standardizes project scaffolding, Makefile workflows, environment secret generation, pre-commit secret scanning, AI context exporting, AI edit application, prompt clipboard management, and local system utilities.

| Component | Technology / Role |
| --- | --- |
| Language & Runtime | Go `1.26.0` (`CGO_ENABLED=0`, static binary) |
| Entry Point | `cmd/reta/main.go` (CLI dispatcher) + `assets.go` (`go:embed` static assets) |
| Shared Task Runner | GNU Make (`lib/base.mk`) and Bash (`lib/check.sh`, `lib/test.sh`) |
| Shell Integration | Bash, Zsh, and PowerShell (`rcd` directory jumper + dynamic `__complete`) |
| Crypto & Terminal | `golang.org/x/crypto` (`bcrypt`), `golang.org/x/term` (TTY/password/width), `golang.org/x/sys` (Win32 console & clipboard) |
| Verification & CI | Go `testing`, Bash suite (`tests/run.sh`), PowerShell suite (`tests/test_windows.ps1`), GitHub Actions |

### External Sibling Module Boundaries (Black-Box)

Core business logic for AI edit review, context export, and system utilities lives in external Go modules treated as black boxes. This repository interacts with them strictly through adapter packages (`internal/apply`, `internal/exporter`, `internal/clean`, `internal/port`) and dependency-injection structs:

| External Module | Adapter Package | Integration Surface (Black-Box Boundary) |
| --- | --- | --- |
| `github.com/eraygdev/reta-apply` | `internal/apply` | `Execute`, `Complete`, `Diagnose`, `SetHUDWithDeps`, `WatcherStatus`, `StopWatcher`, `ShouldSkipTemplateNotice`, `RestartArgs`, `ApplySelectedWithScope`; injected via `libapply.Deps` (clipboard, runtime config, `.retasign` guard, UI notifiers). |
| `github.com/eraygdev/reta-export` | `internal/exporter`, `internal/clip` | `Execute`, `Scaffold`, `Complete`, `Diagnose`, `LatestExportPath`, `ExportsDir`; injected via `libexport.Deps` (`Stdout`/`Stderr`, `HomeDir`, `ConfirmYes`, `RequireSignature`, `CopyFile`). |
| `github.com/eraygdev/reta-system` | `internal/clean`, `internal/port` | `Execute`, `Complete`, `Diagnose`; injected via `libsystem.Deps` (`Stdout`/`Stderr`, `HomeDir`, UI status/prompt/palette callbacks). |

---

## 2. Directory Structure & Naming Conventions

```text
reta-toolkit/
├── assets.go                       # Embeds VERSION, templates/, and lib/{base.mk,test.sh,check.sh}
├── go.mod                          # Go module & local sibling replace directives
├── install.sh                      # Unix source build & symlink installer
├── Makefile                        # Project Makefile powered by lib/base.mk
├── VERSION                         # Semantic version string (SSOT for binary & template version)
├── cmd/reta/                       # Binary entrypoint & command/subsystem dispatcher
├── internal/
│   ├── adopt/                      # Makefile parser, base target matrix generator & converter
│   ├── apply/                      # Adapter for github.com/eraygdev/reta-apply
│   ├── clean/                      # Adapter for github.com/eraygdev/reta-system (clean)
│   ├── cli/                        # POSIX/GNU flag parser & typed ExitError
│   ├── clip/                       # Saved prompt store & OS-specific text/file clipboard
│   ├── config/                     # Persistent settings (~/.config/reta/config)
│   ├── doctor/                     # Health checks, build-info parity & --fix asset repair
│   ├── envfile/                    # init-env marker resolver & env check/list/diff/sync
│   ├── exporter/                   # Adapter for github.com/eraygdev/reta-export
│   ├── fsutil/                     # Atomic writes, text normalization, git & language helpers
│   ├── hint/                       # Makefile `# Next:` comment parser
│   ├── hook/                       # Git pre-commit hook installer & status manager
│   ├── lifecycle/                  # Git/release self-update & safe uninstall
│   ├── modules/                    # Central registry of subsystem.Descriptor instances
│   ├── paths/                      # OS-aware path & tilde/containment utilities
│   ├── port/                       # Adapter for github.com/eraygdev/reta-system (port)
│   ├── projectinit/                # Project template scaffolding & --update orchestrator
│   ├── retasign/                   # .retasign signature, ownership guard & semver check
│   ├── search/                     # Depth-bounded project scanner & rcd jump registry
│   ├── secrets/                    # Tracked/staged/working-tree secret & .env scanner
│   ├── shell/                      # Bash/Zsh/PowerShell shell-init & __complete engine
│   ├── subsystem/                  # Zero-knowledge subsystem Descriptor contract
│   ├── testutil/                   # Shared Go test fixtures, stdio capture & assertions
│   └── ui/                         # ANSI palette, TTY detection, prompts & hints
├── lib/
│   ├── base.mk                     # Shared GNU Make targets & RETA_INTERNAL bridge
│   ├── check.sh                    # Docker-aware linter (ruff, mypy) & test runner
│   └── test.sh                     # Zero-dependency Bash assertion harness
├── scripts/
│   ├── install.sh                  # Prebuilt release installer (Linux/macOS)
│   └── install.ps1                 # Prebuilt release installer (Windows PowerShell)
├── templates/                      # Embedded starter files (.env.example, .gitignore, Makefile, README.md)
└── tests/                          # Go-invoking & integration suites (run.sh, test_*.sh, test_windows.ps1)
```

### Naming & Artifact Conventions

- **OS Build Tags:** Platform-specific implementations use Go build constraints (`*_linux.go`, `*_darwin.go`, `*_windows.go`) in `internal/clip` and `internal/ui`.
- **Managed Blocks:** Sections delimited by `# ===RETA*===` and `# ===========` identify tool-owned blocks inside `Makefile`, `.retaexport`, `~/.bashrc`, `~/.zshrc`, and PowerShell `$PROFILE`.
- **Project Signature:** `.retasign` at a project root marks toolkit ownership (`RETA*rid<12-digits>r` and `template=<semver>`).
- **Hidden Internal Commands:** Commands invoked by `lib/base.mk` or git hooks (`export`, `export-*`, `check-secrets`, `hint`, `template-check`) are gated behind `RETA_INTERNAL=1`.

---

## 3. Layers, Design Patterns & Module Responsibilities

```text
+-----------------------------------------------------------------------+
|                         Presentation / Entry                          |
|   cmd/reta/main.go   |   internal/shell   |   lib/base.mk (Make)      |
+-----------------------------------------------------------------------+
            |                         |                     |
            v                         v                     |
+-----------------------+   +-------------------+           |
|  Core Domain Layer    |   | Subsystem Contract|           |
|  projectinit, adopt,  |   | internal/modules  |           |
|  envfile, secrets,    |   | internal/subsystem|           |
|  hook, search, clip,  |   +-------------------+           |
|  config, doctor,      |             |                     |
|  lifecycle, hint      |             v                     |
+-----------------------+   +-------------------+           |
            |               |  Adapter Layer    |<----------+ (RETA_INTERNAL=1)
            |               |  apply, clean,    |
            |               |  exporter, port   |
            |               +-------------------+
            |                         |
            v                         v
+-----------------------------------------------+   +-------------------+
|           Shared Infrastructure               |   |  External Modules  |
|  cli, fsutil, paths, retasign, ui             |   |  reta-{apply,     |
|  assets.go (go:embed)                         |   |   export,system}  |
+-----------------------------------------------+   +-------------------+
```

### Key Architectural & Design Patterns

- **Command Dispatcher & Registry (`cmd/reta`, `internal/modules`):** `cmd/reta/main.go` maintains a static slice of core `command` structs and delegates external capabilities to `modules.All()`, merging both into unified grouped `reta help` output.
- **Zero-Knowledge Subsystem Contract (`internal/subsystem`):** `subsystem.Descriptor` decouples `cmd/reta`, `doctor`, `projectinit`, and `shell` from external module specifics. Subsystems expose optional lifecycle hooks (`Run`, `Scaffold`, `Complete`, `Diagnose`, `SetHUD`, `WatchIsRunning`, `WatchStop`, `ShouldSkipNotice`) and prefix/alias matchers (`Matches`).
- **Adapter & Dependency Injection (`internal/apply`, `internal/clean`, `internal/exporter`, `internal/port`):** Each adapter builds a module-specific `Deps` struct injecting host I/O, `paths.HomeDir`, clipboard access, `retasign` checks, and `ui` formatters, then maps external `ExitCoder` errors back to `cli.ExitError`.
- **Strategy via Build Tags (`internal/clip`):** Clipboard text/file operations share a single public interface while swapping OS-native backends at compile time (`pbcopy`/`osascript` on macOS, `wl-copy`/`xclip`/`xsel` URI-list on Linux, Win32 `CF_UNICODETEXT`/`CF_HDROP` via `user32.dll`/`kernel32.dll` on Windows).
- **Block Parser & Idempotent Migrator (`internal/adopt`):** Tokenizes existing `Makefile`s into typed blocks (`blank`, `comment`, `directive`, `target`, `raw`), extracts descriptions from legacy `help` recipes, demotes target-less sections, generates `BASE_MATRIX` from embedded `lib/base.mk`, and replaces only `# ===RETA*===`..`# ===========` spans on upgrade.
- **Injected Testability (`internal/lifecycle`):** `lifecycleDeps` isolates HTTP release checks, git subprocess calls, binary atomic swap (including Windows `.old` rename), and watcher restarts so release/update flows run deterministically in unit tests.

---

## 4. Data Flow & Lifecycle

### CLI & Subsystem Execution Flow

```text
User / Shell / Make
   │
   ├─► [rcd] ──► `reta search` ──► writes ~/.cache/reta/last_path ──► shell `cd`
   ├─► [Make target] ──► lib/base.mk (sets RETA_INTERNAL=1) ──► `reta <internal-cmd>`
   └─► [`reta <cmd> [args]`]
          │
          ▼
   cmd/reta/main.go
     ├─ help / --version / __complete ──► immediate dispatch
     ├─ internal command? ──► require RETA_INTERNAL=1 (exit 1 if unset)
     ├─ shouldWarnOutdatedTemplate()? ──► retasign.WarnIfOutdated(".") -> stderr
     │
     ├─► modules.Match(cmd)? ──► Adapter (apply/clean/exporter/port)
     │                              ├─ injects Host Deps (ui, paths, clip, retasign)
     │                              └─ calls external reta-* Execute() -> wrap ExitCoder
     │
     └─► findCommand(cmd)? ──► Core Package (projectinit, envfile, config, clip, etc.)
                                    ├─ cli.Parser parses flags & `--`
                                    ├─ retasign guard (for project-scoped commands)
                                    └─ config HUD change? ──► modules.ApplyHUDSetting()
          │
          ▼
   handleExit(err) ──► cli.ExitError.Code (or 1 on unhandled error, 0 on nil)
```

### Project Scaffolding & Upgrade Lifecycle (`reta init`)

1. **Fresh Init (`reta init [DIR]`):** Copies embedded `templates/*` (generating `Makefile` dynamically with `BASE_MATRIX`), executes `Scaffold` hooks across all registered `modules` (creating `.retaexport`), writes configured `agents-file` (optionally filled from `agents-template`), generates `.retasign`, and registers the directory in `~/.config/reta/projects.txt`.
2. **Update (`reta init --update`):** Upgrades the `# ===RETA*===` block in `Makefile` (creating `Makefile.bak` unless `--no-backup`), updates `template=<version>` in `.retasign`, runs subsystem `Scaffold` in update mode (refreshing `.retaexport` managed header or migrating legacy `.exportignore`), and prompts before overwriting a modified `agents-file`.

---

## 5. Data Models & Single Source of Truth

| Store / Artifact | Location | Owner / Writer | Contents & Lifecycle |
| --- | --- | --- | --- |
| Embedded Toolkit Assets | Compiled binary (`assets.go`) | Build-time (`go:embed`) | SSOT for `VERSION`, `templates/*`, `lib/base.mk`, `lib/check.sh`, `lib/test.sh`. Synced to `~/.reta/lib/` by `doctor --fix` / installers. |
| Config Defaults | `internal/config/config.go` | Read-only map | SSOT for setting keys (`agents-file`, `agents-template`, `editor`, `hints`, `hud`, `hud-browser`, `hud-monitor`, `learn`, `search-depth`) and sanitization rules. |
| Persistent User Settings | `~/.config/reta/config` | `internal/config` | Key-value overrides read at runtime; `--reset` deletes the file to restore defaults. |
| Saved Prompts Store | `~/.config/reta/prompts.json` | `internal/clip` | JSON map of `PromptEntry` (`kind`: `text`\|`file`, `value`, `desc`, `order`), written with `0o600`. |
| Project Registry Cache | `~/.config/reta/projects.txt` | `internal/search` | Sorted absolute paths of signed projects; self-prunes missing/skipped/unsigned entries on validation. |
| Project Signature | `<project>/.retasign` | `internal/retasign` | Project ID (`RETA*rid<12-digits>r`) and `template=<semver>`; persists across updates. |
| Project Secret Env | `<project>/.env` | `internal/envfile` | Generated from `.env.example` (`GENERATE_SECRET`, `AUTO_HASH`, interactive input), written with `0o600`. |
| Ephemeral Jump & Terminal State | `~/.cache/reta/{last_path, terminals/<PID>.cwd}` | `internal/search`, `shell-init`, `reta-apply` | Transient IPC files consumed immediately by `rcd` or read by the HUD watcher. |
| Environment Overrides | Process Env | User / `lib/base.mk` / Hook | `RETA_INTERNAL=1`, `RETA_HINTS`, `RETA_LEARN`, `NO_COLOR`, `FORCE_COLOR`, `CLICOLOR_FORCE`. |

---

## 6. Architectural Rules & Invariants

1. **Internal-Only Command Gate:** `export`, `export-*`, `export-context`, `check-secrets`, `hint`, and `template-check` must never run directly from user CLI without `RETA_INTERNAL=1`; `cmd/reta/main.go` enforces `requireInternalEnv` before dispatching or printing help for `InternalOnly` commands, and omits `Hidden` commands from `reta help`.
2. **Project Ownership Guard (`.retasign`):** Project-scoped commands (`env`, `init-env`, `hook`, `check-secrets`, `export`, and `apply` project ops) must verify a valid `.retasign` signature in the target directory (or valid CWD/git-toplevel parent) before reading secrets, mutating files, or writing exports.
3. **Zero-Knowledge Subsystem Isolation:** Core packages (`cmd/reta`, `doctor`, `projectinit`, `shell`, `lifecycle`) must never import `internal/apply`, `internal/clean`, `internal/exporter`, `internal/port`, or external `github.com/eraygdev/reta-*` packages directly. All integration flows through `subsystem.Descriptor` registered in `internal/modules/modules.go`.
4. **Managed Block Preservation:** Automated upgrades (`reta init --update`, installer shell RC patching) may only replace content inside `# ===RETA*===` ... `# ===========` boundaries. Unclosed markers must abort with an error rather than truncating user files.
5. **Base Target Override Compatibility:** `lib/base.mk` dynamically parses the invoking `Makefile` (`_RETA_PROJ_OVERRIDES`) to omit overridden base targets so GNU Make emits zero duplicate-recipe warnings; `internal/adopt` excludes `check` and `test` from collision-commenting so project-specific quality targets stay active.
6. **Atomic & Private File Writes:** Sensitive files (`.env`, `prompts.json`) must be written via `fsutil.WritePrivateFile` (`0o600` using temp-file + `os.Rename`), never leaving partial writes or world-readable secrets on disk.
7. **Safe Traversal & Uninstall Boundaries:** `reta search` must skip symlinks and `scanSkipDirs` during recursive walks; `reta uninstall` must verify binary symlinks resolve inside `~/.reta` (`paths.IsWithinDir`) and validate `~/.reta` markers (`bin/reta` or `lib/base.mk`) before `os.RemoveAll`.
8. **Static Cross-Platform Purity:** All Go packages must build with `CGO_ENABLED=0` across Linux, macOS, and Windows; OS-specific syscalls, clipboard APIs, and path-casing comparisons must stay isolated behind build tags or `internal/paths` / `internal/ui` helpers.