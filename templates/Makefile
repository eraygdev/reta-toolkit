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

# === BASE_MATRIX ===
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