# Project Makefile (powered by ~/.reta/lib/base.mk)
#
# Rules & usage:
#   - Do NOT define `help:` — `base.mk` generates a combined `help` for all targets.
#   - Override any other base target (e.g. `clean`, `up`) by defining it below
#     `include $(RETA_BASE)`.
#   - Section heading: `# === Section Name ===` (shown as a bold yellow header).
#   - Documented target: `name:  ## Short description`.

RETA_BASE := $(HOME)/.reta/lib/base.mk
ifeq ($(wildcard $(RETA_BASE)),)
$(info ❌ [reta] reta toolkit is not installed.)
$(info Install: git clone https://github.com/eraygdev/reta-toolkit.git ~/.reta && ~/.reta/install.sh)
$(error $(RETA_BASE) missing)
endif
include $(RETA_BASE)

# === BASE_MATRIX ===

# ===========================================================================
# Project Targets
#
# Testing guideline:
#   - Standard assertion library: ~/.reta/lib/test.sh
#   - Place test scripts in tests/ and run via `make test` or `make check`.
# ===========================================================================

TEST_CMD ?= pytest

# === Quality & Tests ===

# Next 1: git status -sb     Review modified files
# Next 2: git commit -m "..." Commit verified changes
check:  ## Run linters (ruff, mypy) and test suite
	@echo "Running code quality checks..."
	@VENV_BIN=$$( [ -d .venv/bin ] && echo ".venv/bin" || ( [ -d venv/bin ] && echo "venv/bin" || echo "" ) ); \
	RUFF=$$( [ -n "$$VENV_BIN" ] && [ -x "$$VENV_BIN/ruff" ] && echo "$$VENV_BIN/ruff" || command -v ruff 2>/dev/null ); \
	MYPY=$$( [ -n "$$VENV_BIN" ] && [ -x "$$VENV_BIN/mypy" ] && echo "$$VENV_BIN/mypy" || command -v mypy 2>/dev/null ); \
	HAS_ERRORS=0; \
	if [ -z "$$RUFF" ]; then \
		printf "  \033[1;33mWARN\033[0m  ruff not found. Install: pip install ruff (or uv add --dev ruff)\n"; \
	else \
		printf "  \033[36m[1/3] Ruff check & format...\033[0m\n"; \
		if ! "$$RUFF" check . || ! "$$RUFF" format --check .; then \
			if [ -t 0 ]; then \
				printf "\n  \033[1;33mApply automatic fixes? [y/N]\033[0m "; \
				read -r ans; \
				case "$$ans" in \
					[yY]|[yY][eE][sS]) \
						"$$RUFF" check --fix . && "$$RUFF" format . && \
						printf "  \033[32mOK\033[0m    ruff fixes applied\n" || HAS_ERRORS=1 ;; \
					*) \
						printf "  \033[2mSkipped automatic fixes.\033[0m\n"; HAS_ERRORS=1 ;; \
				esac; \
			else \
				HAS_ERRORS=1; \
			fi; \
		else \
			printf "  \033[32mOK\033[0m    ruff passed\n"; \
		fi; \
	fi; \
	if [ -z "$$MYPY" ]; then \
		printf "  \033[1;33mWARN\033[0m  mypy not found. Install: pip install mypy (or uv add --dev mypy)\n"; \
	else \
		printf "  \033[36m[2/3] Mypy type check...\033[0m\n"; \
		if ! "$$MYPY" . ; then \
			HAS_ERRORS=1; \
		else \
			printf "  \033[32mOK\033[0m    mypy passed\n"; \
		fi; \
	fi; \
	printf "  \033[36m[3/3] Running tests...\033[0m\n"; \
	if command -v $(firstword $(TEST_CMD)) >/dev/null 2>&1 || ( [ -n "$$VENV_BIN" ] && [ -x "$$VENV_BIN/$(firstword $(TEST_CMD))" ] ); then \
		CMD=$$( [ -n "$$VENV_BIN" ] && [ -x "$$VENV_BIN/$(firstword $(TEST_CMD))" ] && echo "$$VENV_BIN/$(TEST_CMD)" || echo "$(TEST_CMD)" ); \
		$$CMD || HAS_ERRORS=1; \
	else \
		printf "  \033[2mNo test runner found ($(TEST_CMD)). Customize TEST_CMD in Makefile.\033[0m\n"; \
	fi; \
	if [ "$$HAS_ERRORS" -ne 0 ]; then \
		printf "\n  \033[31mFAIL\033[0m  Code quality checks failed.\n"; \
		exit 1; \
	fi; \
	printf "\n  \033[32mOK\033[0m    All checks passed.\n"
	@$(NEXT)