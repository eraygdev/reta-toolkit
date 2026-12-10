COMPOSE = $(eval COMPOSE := $(shell docker compose version >/dev/null 2>&1 && echo "docker compose" || echo "docker-compose"))$(COMPOSE)
REQUIRE_COMPOSE = @if [ ! -f docker-compose.yml ] && [ ! -f docker-compose.yaml ] && [ ! -f compose.yml ] && [ ! -f compose.yaml ]; then echo "Error: No compose file found. This project is not Docker-based."; exit 1; fi
RESOLVE_EXPORTER = if command -v reta >/dev/null 2>&1 && reta export --help >/dev/null 2>&1; then EXPORTER="reta export"; elif [ -x "$(_RETA_HOME)/.reta/lib/export-context" ]; then EXPORTER="$(_RETA_HOME)/.reta/lib/export-context"; else echo "Error: export-context not found"; exit 1; fi
RUN_EXPORT = @$(RESOLVE_EXPORTER); if [ "$(SRC)" = "." ]; then $$EXPORTER --dir "$(DIR)" $(1); elif [ "$(DIR)" = "." ]; then $$EXPORTER -r "$(SRC)" -o "$(CURDIR)/project_export.md" $(1); else d="$(DIR)"; case "$$d" in ~) d="$(_RETA_HOME)" ;; ~/*) d="$(_RETA_HOME)/$$(printf '%s\n' "$$d" | cut -c3-)" ;; /*) ;; *) d="$(CURDIR)/$$d" ;; esac; $$EXPORTER -r "$(SRC)" -o "$$d/project_export.md" $(1); fi
COPY_EXPORT = @if ! command -v reta >/dev/null 2>&1; then echo "Error: reta is required for clipboard copy"; exit 1; fi; if [ "$(DIR)" = "." ]; then reta c export --file "$(CURDIR)/project_export.md"; else d="$(DIR)"; case "$$d" in ~) d="$(_RETA_HOME)" ;; ~/*) d="$(_RETA_HOME)/$$(printf '%s\n' "$$d" | cut -c3-)" ;; /*) ;; *) d="$(CURDIR)/$$d" ;; esac; reta c export --file "$$d/project_export.md"; fi

# ═══════════════════════════════════════════════════════════
# reta / lib/base.mk
# Shared make targets for all projects.
# Path: ~/.reta/lib/base.mk
# ═══════════════════════════════════════════════════════════

_RETA_HOME := $(subst \,/,$(if $(HOME),$(HOME),$(USERPROFILE)))

# Resolve Git Bash on native Windows make (PowerShell/CMD) before $(shell ...) runs.
ifeq ($(OS),Windows_NT)
ifeq ($(wildcard /bin/bash),)
ifneq ($(filter cmd.exe CMD.EXE,$(notdir $(subst \,/,$(SHELL)))),)
_RETA_WIN_BIN := $(shell if exist "$(ProgramFiles)\Git\usr\bin\bash.exe" (echo $(ProgramFiles)\Git\usr\bin) else if exist "$(ProgramFiles(x86))\Git\usr\bin\bash.exe" (echo $(ProgramFiles(x86))\Git\usr\bin) else if exist "$(LOCALAPPDATA)\Programs\Git\usr\bin\bash.exe" (echo $(LOCALAPPDATA)\Programs\Git\usr\bin) else if exist "$(USERPROFILE)\scoop\apps\git\current\usr\bin\bash.exe" (echo $(USERPROFILE)\scoop\apps\git\current\usr\bin) else if exist "C:\msys64\usr\bin\bash.exe" echo C:\msys64\usr\bin)
ifeq ($(_RETA_WIN_BIN),)
_RETA_GIT_CAND := $(patsubst %/cmd/git.exe,%/usr/bin,$(subst \,/,$(shell where git 2>nul)))
ifneq ($(_RETA_GIT_CAND),)
_RETA_WIN_BIN := $(shell if exist "$(subst /,\,$(_RETA_GIT_CAND))\bash.exe" echo $(subst /,\,$(_RETA_GIT_CAND)))
endif
endif
ifeq ($(_RETA_WIN_BIN),)
$(info [reta] Git Bash (bash.exe) not found for Windows make.)
$(info Install: Git for Windows (https://git-scm.com/download/win) or run inside Git Bash/WSL.)
$(error POSIX shell missing)
endif
_RETA_WIN_BIN_POSIX := $(subst \,/,$(_RETA_WIN_BIN))
SHELL := $(_RETA_WIN_BIN_POSIX)/bash.exe
export PATH := $(_RETA_WIN_BIN);$(PATH)
_RETA_AWK := "$(_RETA_WIN_BIN_POSIX)/awk.exe"
_RETA_GREP := "$(_RETA_WIN_BIN_POSIX)/grep.exe"
else
_RETA_WIN_BASH := $(shell command -v bash 2>/dev/null)
ifeq ($(_RETA_WIN_BASH),)
SHELL := sh.exe
else
_RETA_WIN_BASH_WIN := $(shell cygpath -m "$(_RETA_WIN_BASH)" 2>/dev/null)
SHELL := $(if $(_RETA_WIN_BASH_WIN),$(_RETA_WIN_BASH_WIN),$(_RETA_WIN_BASH))
endif
_RETA_AWK := awk
_RETA_GREP := grep
endif
else
SHELL := /bin/bash
_RETA_AWK := awk
_RETA_GREP := grep
endif
else
SHELL := /bin/bash
_RETA_AWK := awk
_RETA_GREP := grep
endif

export RETA_INTERNAL := 1
.DEFAULT_GOAL := help
DIR ?= exports
SRC ?= .
TEST_CMD ?= $(if $(wildcard tests/run.sh),bash tests/run.sh,pytest)

# Skip overridden project targets.
_RETA_TOP_MAKEFILE := $(subst \,/,$(firstword $(MAKEFILE_LIST)))
_RETA_SELF_MAKEFILE := $(subst \,/,$(lastword $(MAKEFILE_LIST)))
ifneq ($(abspath $(_RETA_TOP_MAKEFILE)),$(abspath $(_RETA_SELF_MAKEFILE)))
_RETA_PROJ_OVERRIDES := $(shell $(_RETA_AWK) 'function flush_pending() { pending = ""; cont = 0 } { sub(/\r$$/, "") } /^\t/ { if (pending != "") { out = out " " pending; flush_pending() } next } /^[ \t]*(\043.*)?$$/ { next } { line = $$0; sub(/\043.*$$/, "", line); if (cont) { cont = (line ~ /\\$$/); next } if (line ~ /^[ \t]*(override[ \t]+|export[ \t]+)?[A-Za-z0-9_.-]+[ \t]*(\+|=|:=|\?=|!=|::=)/) { flush_pending(); next } if (line ~ /^[A-Za-z0-9_-][A-Za-z0-9_.-]*([ \t]+[A-Za-z0-9_-][A-Za-z0-9_.-]*)*:[ \t]*([^=:]|$$)/) { colon = index(line, ":"); lhs = substr(line, 1, colon - 1); rhs = substr(line, colon + 1); if (rhs ~ /;/) { out = out " " lhs; flush_pending(); next } if (rhs ~ /^[ \t]*(export[ \t]+|override[ \t]+|private[ \t]+)?[A-Za-z0-9_.-]+[ \t]*(\+|=|:=|\?=|!=|::=)/) { flush_pending(); next } pending = lhs; cont = (line ~ /\\$$/); next } flush_pending() } END { print out }' "$(_RETA_TOP_MAKEFILE)" 2>/dev/null)
else
_RETA_PROJ_OVERRIDES :=
endif

ifneq ($(wildcard .retasign),)
_RETA_TPL_CHECK := $(shell command -v reta >/dev/null 2>&1 && RETA_INTERNAL=1 reta template-check --help >/dev/null 2>&1 && RETA_INTERNAL=1 reta template-check || true)
endif

LEARN ?= $(shell if [ "$${RETA_LEARN:-}" = "on" ]; then echo on; elif [ "$${RETA_LEARN:-}" = "off" ]; then echo off; elif [ -f "$(_RETA_HOME)/.config/reta/config" ] && $(_RETA_GREP) -qs '^learn=on' "$(_RETA_HOME)/.config/reta/config"; then echo on; else echo off; fi)
ifeq ($(LEARN),on)
SHOW_CMD = @printf "  \033[2mCommand: %s\033[0m\n" "$(1)"
else
SHOW_CMD = @:
endif

NEXT = @command -v reta >/dev/null 2>&1 && reta hint "$@" || true

# === Help ===

ifeq ($(filter help,$(_RETA_PROJ_OVERRIDES)),)
# cmd: make help (default)
help:  ## Show all targets (base + project)
	@echo "Available targets:"
	@awk -v dir="$(DIR)" -v overrides="$(_RETA_PROJ_OVERRIDES)" 'BEGIN {FS = ":([^=][^#]*)?## "; pending = ""; split(overrides, ov, " "); for (i in ov) if (ov[i] != "") skip[ov[i]] = 1} \
	  { sub(/\r$$/, "") } \
	  /^# === / { \
	    line = $$0; \
	    sub(/^# === /, "", line); \
	    sub(/ ===$$/, "", line); \
	    pending = line; \
	    next \
	  } \
	  /^[a-zA-Z0-9_.-]+:([^=][^#]*)?## / { \
	    if ($$1 in skip) { next } \
	    if (pending != "") { \
	      print ""; \
	      printf "  \033[1;33m%s\033[0m\n", pending; \
	      pending = ""; \
	    } \
	    desc = $$2; \
	    gsub(/\$$\(DIR\)/, dir, desc); \
	    printf "  \033[36m%-18s\033[0m %s\n", $$1, desc \
	  }' "$(_RETA_HOME)/.reta/lib/base.mk"
	@proj=$$(awk 'BEGIN {FS = ":([^=][^#]*)?## "; pending = ""; first = 1} \
	  { sub(/\r$$/, "") } \
	  /^# === / { \
	    line = $$0; \
	    sub(/^# === /, "", line); \
	    sub(/ ===$$/, "", line); \
	    pending = line; \
	    next \
	  } \
	  /^[a-zA-Z0-9_.-]+:([^=][^#]*)?## / { \
	    if (pending != "") { \
	      print ""; \
	      printf "  \033[1;33m%s\033[0m\n", pending; \
	      pending = ""; \
	      first = 0; \
	    } else if (first) { \
	      print ""; \
	      first = 0; \
	    } \
	    printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2 \
	  }' "$(_RETA_TOP_MAKEFILE)"); \
	if [ -n "$$proj" ]; then \
	  echo ""; \
	  printf "  \033[2m────────────────────────────────────────\033[0m\n"; \
	  printf "  \033[1;35mProject-specific targets\033[0m\n"; \
	  printf "%s\n" "$$proj"; \
	fi
endif

ifeq ($(filter help-base,$(_RETA_PROJ_OVERRIDES)),)
# cmd: make help-base
help-base:  ## Show only base targets
	@echo "Base targets:"
	@awk -v dir="$(DIR)" 'BEGIN {FS = ":([^=][^#]*)?## "; pending = ""} \
	  { sub(/\r$$/, "") } \
	  /^# === / { \
	    line = $$0; \
	    sub(/^# === /, "", line); \
	    sub(/ ===$$/, "", line); \
	    pending = line; \
	    next \
	  } \
	  /^[a-zA-Z0-9_.-]+:([^=][^#]*)?## / { \
	    if (pending != "") { \
	      print ""; \
	      printf "  \033[1;33m%s\033[0m\n", pending; \
	      pending = ""; \
	    } \
	    desc = $$2; \
	    gsub(/\$$\(DIR\)/, dir, desc); \
	    printf "  \033[36m%-18s\033[0m %s\n", $$1, desc \
	  }' "$(_RETA_HOME)/.reta/lib/base.mk"
endif

ifeq ($(filter help-project,$(_RETA_PROJ_OVERRIDES)),)
# cmd: make help-project
help-project:  ## Show only project-specific targets
	@echo "Project-specific targets:"
	@awk 'BEGIN {FS = ":([^=][^#]*)?## "; pending = ""} \
	  { sub(/\r$$/, "") } \
	  /^# === / { \
	    line = $$0; \
	    sub(/^# === /, "", line); \
	    sub(/ ===$$/, "", line); \
	    pending = line; \
	    next \
	  } \
	  /^[a-zA-Z0-9_.-]+:([^=][^#]*)?## / { \
	    if (pending != "") { \
	      print ""; \
	      printf "  \033[1;33m%s\033[0m\n", pending; \
	      pending = ""; \
	    } \
	    printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2 \
	  }' "$(_RETA_TOP_MAKEFILE)"
endif

# === Docker ===

ifeq ($(filter up,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose up -d
up:  ## Start the stack
	$(REQUIRE_COMPOSE)
	$(call SHOW_CMD,$(COMPOSE) up -d)
	@$(COMPOSE) up -d
endif

ifeq ($(filter down,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose down
down:  ## Stop the stack
	$(REQUIRE_COMPOSE)
	$(call SHOW_CMD,$(COMPOSE) down)
	@$(COMPOSE) down
endif

ifeq ($(filter restart,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose restart
restart:  ## Restart services
	$(REQUIRE_COMPOSE)
	$(call SHOW_CMD,$(COMPOSE) restart)
	@$(COMPOSE) restart
endif

ifeq ($(filter rebuild,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose up -d --build --force-recreate
rebuild:  ## Rebuild and restart (force-recreate)
	$(REQUIRE_COMPOSE)
	$(call SHOW_CMD,$(COMPOSE) up -d --build --force-recreate)
	@$(COMPOSE) up -d --build --force-recreate
endif

ifeq ($(filter ps,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose ps
ps:  ## Show service status
	$(REQUIRE_COMPOSE)
	$(call SHOW_CMD,$(COMPOSE) ps)
	@$(COMPOSE) ps
endif

ifeq ($(filter sh,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose exec $(SERVICE) sh
sh:  ## Open shell in a container (make sh SERVICE=api)
	$(REQUIRE_COMPOSE)
	@if [ -z "$(SERVICE)" ]; then \
		echo "Error: usage: make sh SERVICE=<service>"; \
		echo ""; \
		echo "Available services:"; \
		$(COMPOSE) config --services 2>/dev/null | sed 's/^/  - /' || echo "  ($(COMPOSE) config unavailable)"; \
		exit 1; \
	fi
	$(call SHOW_CMD,$(COMPOSE) exec $(SERVICE) sh)
	@$(COMPOSE) exec $(SERVICE) sh
endif

# === Logs ===

ifeq ($(filter logs,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose logs -f --tail 50
logs:  ## Stream logs (this terminal)
	$(call SHOW_CMD,$(COMPOSE) logs -f --tail 50)
	@$(COMPOSE) logs -f --tail 50
endif

ifeq ($(filter logs-all,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose logs --no-log-prefix -f --tail 50
logs-all:  ## Stream logs from all services (no prefix)
	$(call SHOW_CMD,$(COMPOSE) logs --no-log-prefix -f --tail 50)
	@$(COMPOSE) logs --no-log-prefix -f --tail 50
endif

ifeq ($(filter logs-t,$(_RETA_PROJ_OVERRIDES)),)
# cmd: open terminal tab running docker compose logs -f --tail 50
logs-t:  ## Stream logs in a new terminal tab
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		osascript -e 'tell application "Terminal" to do script "cd \"$(CURDIR)\" && $(COMPOSE) logs -f --tail 50"' >/dev/null 2>&1 || \
		(echo "Warning: could not open Terminal.app, falling back to 'make logs'"; cd "$(CURDIR)" && $(COMPOSE) logs -f --tail 50); \
	else \
		gnome-terminal --tab -- bash -c "cd \"$(CURDIR)\" && $(COMPOSE) logs -f --tail 50; exec bash" 2>/dev/null || \
		x-terminal-emulator -e "bash -c 'cd \"$(CURDIR)\" && $(COMPOSE) logs -f --tail 50'" 2>/dev/null || \
		konsole --new-tab -e bash -c "cd \"$(CURDIR)\" && $(COMPOSE) logs -f --tail 50" 2>/dev/null || \
		(echo "Warning: could not open new tab, falling back to 'make logs'"; cd "$(CURDIR)" && $(COMPOSE) logs -f --tail 50); \
	fi
endif

ifeq ($(filter logs-errors,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose logs -f --tail 0 | grep -iE "error|fatal|exception|traceback"
logs-errors:  ## Stream only errors (live filter)
	@$(COMPOSE) logs -f --tail 0 2>&1 | grep --line-buffered -iE "error|fatal|exception|traceback"
endif

ifeq ($(filter logs-warn,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker compose logs -f --tail 0 | grep -iE "warn"
logs-warn:  ## Stream only warnings (live filter)
	@$(COMPOSE) logs -f --tail 0 2>&1 | grep --line-buffered -iE "warn"
endif

# === Clean ===

ifeq ($(filter clean,$(_RETA_PROJ_OVERRIDES)),)
# cmd: delete __pycache__, *.pyc, .pytest_cache, coverage
clean:  ## Remove Python caches
	@find . -type d -name "__pycache__" -exec rm -rf {} + 2>/dev/null || true
	@find . -type f -name "*.pyc" -delete 2>/dev/null || true
	@find . -type d \( -name ".pytest_cache" -o -name ".mypy_cache" -o -name ".ruff_cache" \) -exec rm -rf {} + 2>/dev/null || true
	@rm -rf .coverage coverage.xml htmlcov 2>/dev/null || true
	@echo "Cache cleaned."
endif

ifeq ($(filter clean-docker,$(_RETA_PROJ_OVERRIDES)),)
# cmd: docker builder prune -f && docker image prune -f && docker container prune -f
clean-docker:  ## Safe docker prune (volumes preserved)
	$(call SHOW_CMD,docker builder prune -f && docker image prune -f && docker container prune -f)
	@docker builder prune -f
	@docker image prune -f
	@docker container prune -f
	@echo "Cleaned (volumes preserved)."
endif

# === Export ===

ifeq ($(filter export,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta export --dir $(DIR)
export:  ## Export source for AI context (DIR=$(DIR))
	$(call RUN_EXPORT,)
endif

ifeq ($(filter clean-export,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta export --dir $(DIR) --clean
clean-export:  ## Remove old export and regenerate (DIR=$(DIR))
	$(call RUN_EXPORT,--clean)
endif

ifeq ($(filter export-c,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta export --dir $(DIR) && reta c export
export-c:  ## Export source and copy export file to clipboard (DIR=$(DIR))
	$(call RUN_EXPORT,)
	$(COPY_EXPORT)
endif

ifeq ($(filter export-code,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta export --dir $(DIR) --code
export-code:  ## Export source code only, excluding tests and README (DIR=$(DIR))
	$(call RUN_EXPORT,--code)
endif

ifeq ($(filter export-code-c,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta export --dir $(DIR) --code && reta c export
export-code-c:  ## Export source code only and copy to clipboard (DIR=$(DIR))
	$(call RUN_EXPORT,--code)
	$(COPY_EXPORT)
endif

ifeq ($(filter clean-exports,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta export --dir $(DIR) --clean-exports
clean-exports:  ## Delete all files inside exports/ (with confirmation)
	@$(RESOLVE_EXPORTER); $$EXPORTER --dir "$(DIR)" --clean-exports
endif

# === Git ===

ifeq ($(filter git-sync,$(_RETA_PROJ_OVERRIDES)),)
# cmd: git fetch --prune && git pull --rebase (deletes gone branches)
git-sync:  ## Fetch, rebase, delete gone branches
	$(call SHOW_CMD,git fetch --prune && git pull --rebase)
	@git fetch --prune
	@git pull --rebase
	@git branch -vv | awk '/: gone\]/ { if ($$1 == "*" || $$1 == "+") next; print $$1 }' | xargs -r git branch -D 2>/dev/null || \
	 git branch -vv | awk '/: gone\]/ { if ($$1 == "*" || $$1 == "+") next; print $$1 }' | xargs git branch -D 2>/dev/null || true
	@echo "Sync complete."
endif

ifeq ($(filter git-status,$(_RETA_PROJ_OVERRIDES)),)
# cmd: git status -sb
git-status:  ## Short git status
	$(call SHOW_CMD,git status -sb)
	@git status -sb
endif

# === Security ===

ifeq ($(filter check-secrets,$(_RETA_PROJ_OVERRIDES)),)
# cmd: reta check-secrets
check-secrets:  ## Scan repo for tracked .env files and leaked secrets
	$(call SHOW_CMD,reta check-secrets)
	@if command -v reta >/dev/null 2>&1 && reta check-secrets --help >/dev/null 2>&1; then \
		reta check-secrets; \
	elif [ -x "$(_RETA_HOME)/.reta/lib/check-secrets" ]; then \
		"$(_RETA_HOME)/.reta/lib/check-secrets"; \
	else \
		echo "Error: check-secrets not found"; \
		exit 1; \
	fi
endif

# === Quality & Tests ===

ifeq ($(filter check,$(_RETA_PROJ_OVERRIDES)),)
# cmd: check.sh (ruff, mypy, $(TEST_CMD))
# Next 1: git status -sb     Review modified files
# Next 2: git commit -m "..." Commit verified changes
check:  ## Run linters (ruff, mypy) and test suite
	$(call SHOW_CMD,$(_RETA_HOME)/.reta/lib/check.sh)
	@if [ ! -x "$(_RETA_HOME)/.reta/lib/check.sh" ]; then echo "Error: ~/.reta/lib/check.sh missing. Run 'reta doctor --fix'."; exit 1; fi
	@RETA_TEST_CMD='$(subst ','\'',$(TEST_CMD))' "$(_RETA_HOME)/.reta/lib/check.sh" $(if $(SERVICE),--service "$(SERVICE)")
	@$(NEXT)
endif

ifeq ($(filter test,$(_RETA_PROJ_OVERRIDES)),)
# cmd: check.sh --test-only ($(TEST_CMD))
test:  ## Run test suite (uses TEST_CMD)
	$(call SHOW_CMD,$(_RETA_HOME)/.reta/lib/check.sh --test-only)
	@if [ ! -x "$(_RETA_HOME)/.reta/lib/check.sh" ]; then echo "Error: ~/.reta/lib/check.sh missing. Run 'reta doctor --fix'."; exit 1; fi
	@RETA_TEST_CMD='$(subst ','\'',$(TEST_CMD))' "$(_RETA_HOME)/.reta/lib/check.sh" --test-only $(if $(SERVICE),--service "$(SERVICE)")
endif

# --- PHONY ---

.PHONY: help help-base help-project \
        up down restart rebuild ps sh \
        logs logs-all logs-t logs-errors logs-warn \
        clean clean-docker \
        export export-c export-code export-code-c clean-export clean-exports \
        git-sync git-status \
        check-secrets \
        check test