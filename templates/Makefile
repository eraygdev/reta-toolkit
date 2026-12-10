# ===RETA*===
# DO NOT EDIT THIS BLOCK — managed by reta (update with: reta init --update).
#
# Rules & usage:
#   - Help target:        Do NOT define `help:` — `base.mk` generates a combined `help` for all targets.
#   - Base overrides:     Override any base target (e.g. `clean`, `up`, `check`, `test`) below `# ===========`.
#   - Section heading:    `# === Section Name ===` (shown as a bold yellow header).
#   - Documented target:  `name:  ## Short description` (targets without `##` run normally, but stay hidden from `make help`).
#   - Next-step hints:    Place `# Next 1: <cmd>  <desc>` (or `# Next: ...`) directly above a target and
#                         end its recipe with `@$(NEXT)`. Respects `RETA_HINTS=off` and `reta config hints off`.

_RETA_HOME := $(subst \,/,$(if $(HOME),$(HOME),$(USERPROFILE)))
RETA_BASE := $(_RETA_HOME)/.reta/lib/base.mk
ifeq ($(wildcard $(RETA_BASE)),)
$(info [reta] reta toolkit is not installed.)
$(info Install: $(if $(filter Windows_NT,$(OS)),irm https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.ps1 | iex,curl -fsSL https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.sh | sh))
$(error $(RETA_BASE) missing)
endif
include $(RETA_BASE)

# === BASE_MATRIX ===
# ===========

# ===========================================================================
# Project Targets
#
# Quality & Test Runner (~/.reta/lib/check.sh):
#   - `make check`:       runs linters (ruff, mypy) + $(TEST_CMD).
#   - `make test`:        runs $(TEST_CMD) only.
#   - Execution:          auto-detects host (.venv/PATH) or active Docker containers.
#   - TEST_CMD:           test runner command (default: bash tests/run.sh, fallback: pytest).
#   - SERVICE:            optional Compose service filter (auto-detects if unset).
#
# Test Suite Helper (~/.reta/lib/test.sh):
#   - Source in bash tests for assertions (assert_eq, assert_contains), run_test, and report:
#       source "$HOME/.reta/lib/test.sh"
#       run_test "unit" pytest
#       report
# ===========================================================================

TEST_CMD ?= $(if $(wildcard tests/run.sh),bash tests/run.sh,pytest)