# ===RETA*===
# DO NOT EDIT THIS BLOCK — managed by reta (update with: reta init --update).
#
# Rules & usage:
#   - Do NOT define `help:` — `base.mk` generates a combined `help` for all targets.
#   - Override any base target (e.g. `clean`, `up`, `check`, `test`) below `# ===========`.
#   - Section heading: `# === Section Name ===` (shown as a bold yellow header).
#   - Documented target: `name:  ## Short description` (targets without `##` run
#     normally, but stay hidden from `make help`).
#   - Next-step hints: place `# Next 1: <cmd>  <desc>` (or `# Next: ...`) directly
#     above a target and end its recipe with `@$(NEXT)`. Respects
#     `RETA_HINTS=off` and `reta config hints off`.

RETA_BASE := $(HOME)/.reta/lib/base.mk
ifeq ($(wildcard $(RETA_BASE)),)
$(info ❌ [reta] reta toolkit is not installed.)
$(info Install: git clone https://github.com/eraygdev/reta-toolkit.git ~/.reta && ~/.reta/install.sh)
$(error $(RETA_BASE) missing)
endif
include $(RETA_BASE)

# Inherited base targets (from ~/.reta/lib/base.mk):
#   help           Show all targets (base + project)                                 -> make help (default)
#   help-base      Show only base targets                                            -> make help-base
#   help-project   Show only project-specific targets                                -> make help-project
#   up             Start the stack                                                   -> docker compose up -d
#   down           Stop the stack                                                    -> docker compose down
#   restart        Restart services                                                  -> docker compose restart
#   rebuild        Rebuild and restart (force-recreate)                              -> docker compose up -d --build --force-recreate
#   ps             Show service status                                               -> docker compose ps
#   sh             Open shell in a container (make sh SERVICE=api)                   -> docker compose exec $(SERVICE) sh
#   logs           Stream logs (this terminal)                                       -> docker compose logs -f --tail 50
#   logs-all       Stream logs from all services (no prefix)                         -> docker compose logs --no-log-prefix -f --tail 50
#   logs-t         Stream logs in a new terminal tab                                 -> open terminal tab running docker compose logs -f --tail 50
#   logs-errors    Stream only errors (live filter)                                  -> docker compose logs -f --tail 0 | grep -iE "error|fatal|exception|traceback"
#   logs-warn      Stream only warnings (live filter)                                -> docker compose logs -f --tail 0 | grep -iE "warn"
#   clean          Remove Python caches                                              -> delete __pycache__, *.pyc, .pytest_cache, coverage
#   clean-docker   Safe docker prune (volumes preserved)                             -> docker builder prune -f && docker image prune -f && docker container prune -f
#   export         Export source for AI context (DIR=$(DIR))                         -> reta export --dir $(DIR)
#   clean-export   Remove old export and regenerate (DIR=$(DIR))                     -> reta export --dir $(DIR) --clean
#   export-c       Export source and copy export file to clipboard (DIR=$(DIR))      -> reta export --dir $(DIR) && reta c export
#   export-code    Export source code only, excluding tests and README (DIR=$(DIR))  -> reta export --dir $(DIR) --code
#   export-code-c  Export source code only and copy to clipboard (DIR=$(DIR))        -> reta export --dir $(DIR) --code && reta c export
#   clean-exports  Delete all files inside exports/ (with confirmation)              -> reta export --dir $(DIR) --clean-exports
#   git-sync       Fetch, rebase, delete gone branches                               -> git fetch --prune && git pull --rebase (deletes gone branches)
#   git-status     Short git status                                                  -> git status -sb
#   check-secrets  Scan repo for tracked .env files and leaked secrets               -> reta check-secrets
#   check          Run linters (ruff, mypy) and test suite                           -> check.sh (ruff, mypy, $(TEST_CMD))
#   test           Run test suite (uses TEST_CMD)                                    -> check.sh --test-only ($(TEST_CMD))
# ===========

# ===========================================================================
# Project Targets
#
# Quality & Test Runner (~/.reta/lib/check.sh):
#   - `make check` runs ruff, mypy, and `$(TEST_CMD)`. `make test` runs only
#     `$(TEST_CMD)` (both targets are provided by base.mk).
#   - Host vs Docker: checks `.venv/bin`, `venv/bin`, and host `PATH` first. If
#     a tool is missing on host and a Compose file exists, it inspects running
#     containers (`docker exec`). If Docker or containers are stopped, it prints
#     a clear warning instead of a misleading install hint.
#   - `SERVICE`: optional (`SERVICE ?= app` or `make check SERVICE=app`). Leave
#     unset to auto-detect across all running Compose containers.
#   - `TEST_CMD`: defaults to `bash tests/run.sh` if `tests/run.sh` exists,
#     otherwise `pytest`. Multi-word commands/flags work (e.g.
#     `TEST_CMD ?= python -m pytest -q`).
#
# Test formatting & assertion library (~/.reta/lib/test.sh):
#   - Source `~/.reta/lib/test.sh` inside your Bash test scripts (e.g.
#     `tests/run.sh`) for colored PASS/FAIL output, assertions (`assert_eq`,
#     `assert_contains`, `assert_exit_code`), `run_test`, and `report`.
#   - Example `tests/run.sh`:
#       source "$HOME/.reta/lib/test.sh"
#       test_unit() { pytest -q; }   # works with any CLI, Go, or Python command
#       run_test "unit suite" test_unit
#       report
# ===========================================================================

TEST_CMD ?= $(if $(wildcard tests/run.sh),bash tests/run.sh,pytest)

# === Tests ===

check:  ## Run gofmt check, go vet, and full test suite
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "gofmt required:"; echo "$$unformatted"; exit 1; fi
	@go vet ./...
	@bash tests/run.sh

test-go:  ## Run Go unit tests (verbose, no cache)
	@go test -v -count=1 ./...

test-v:  ## Run full test suite with verbose Go output
	@bash tests/run.sh -v

.PHONY: check test-go test-v
