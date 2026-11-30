# Project Makefile (powered by ~/.reta/lib/base.mk)
#
# Rules & usage:
#   - Do NOT define `help:` — `base.mk` generates a combined `help` for all targets.
#   - Override any other base target (e.g. `clean`, `up`) by defining it below
#     `include $(RETA_BASE)`. (Converted Makefiles comment out colliding rules
#     first; uncomment any of them to restore your custom behavior.)
#   - Section heading: `# === Section Name ===` (shown as a bold yellow header).
#   - Documented target: `name:  ## Short description` (targets without `##`
#     still run normally, but stay hidden from `make help`).

RETA_BASE := $(HOME)/.reta/lib/base.mk
ifeq ($(wildcard $(RETA_BASE)),)
$(info ❌ [reta] reta toolkit is not installed.)
$(info Install: git clone https://github.com/eraygdev/reta-toolkit.git ~/.reta && ~/.reta/install.sh)
$(error $(RETA_BASE) missing)
endif
include $(RETA_BASE)

# Inherited base targets (from ~/.reta/lib/base.mk):
#   help           Show all targets (base + project)                     -> make help (default)
#   help-base      Show only base targets                                -> make help-base
#   help-project   Show only project-specific targets                    -> make help-project
#   up             Start the stack                                       -> docker compose up -d
#   down           Stop the stack                                        -> docker compose down
#   restart        Restart services                                      -> docker compose restart
#   rebuild        Rebuild and restart (force-recreate)                  -> docker compose up -d --build --force-recreate
#   ps             Show service status                                   -> docker compose ps
#   sh             Open shell in a container (make sh SERVICE=api)       -> docker compose exec $(SERVICE) sh
#   logs           Stream logs (this terminal)                           -> docker compose logs -f --tail 50
#   logs-all       Stream logs from all services (no prefix)             -> docker compose logs --no-log-prefix -f --tail 50
#   logs-t         Stream logs in a new terminal tab                     -> open terminal tab running docker compose logs -f --tail 50
#   logs-errors    Stream only errors (live filter)                      -> docker compose logs -f --tail 0 | grep -iE "error|fatal|exception|traceback"
#   logs-warn      Stream only warnings (live filter)                    -> docker compose logs -f --tail 0 | grep -iE "warn"
#   clean          Remove Python caches                                  -> delete __pycache__, *.pyc, .pytest_cache, coverage
#   clean-docker   Safe docker prune (volumes preserved)                 -> docker builder prune -f && docker image prune -f && docker container prune -f
#   export         Export source for AI context (DIR=$(DIR))             -> reta export --dir $(DIR)
#   clean-export   Remove old export and regenerate (DIR=$(DIR))         -> reta export --dir $(DIR) --clean
#   clean-exports  Delete all files inside exports/ (with confirmation)  -> reta export --dir $(DIR) --clean-exports
#   git-sync       Fetch, rebase, delete gone branches                   -> git fetch --prune && git pull --rebase (deletes gone branches)
#   git-status     Short git status                                      -> git status -sb
#   check-secrets  Scan repo for tracked .env files and leaked secrets   -> reta check-secrets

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
	\
	if [ -z "$$RUFF" ]; then \
		printf "  \033[1;33mWARN\033[0m  ruff not found. Install: pip install ruff (or uv add --dev ruff)\n"; \
	else \
		printf "  \033[36m[1/3] Ruff scanning...\033[0m\n"; \
		LINT_OUT=$$("$$RUFF" check . 2>&1) || LINT_ERR=1; \
		FMT_OUT=$$("$$RUFF" format --check . 2>&1) || FMT_ERR=1; \
		if [ -n "$${LINT_ERR:-}" ] || [ -n "$${FMT_ERR:-}" ]; then \
			[ -n "$${LINT_ERR:-}" ] && printf "%s\n" "$$LINT_OUT"; \
			[ -n "$${FMT_ERR:-}" ] && printf "%s\n" "$$FMT_OUT"; \
			if [ -t 0 ]; then \
				printf "\n  \033[1;33mFix issues automatically with 'ruff check --fix' and 'ruff format'? [y/N]\033[0m "; \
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
			printf "  \033[32mOK\033[0m    ruff lint & format passed\n"; \
		fi; \
	fi; \
	\
	if [ -z "$$MYPY" ]; then \
		printf "  \033[1;33mWARN\033[0m  mypy not found. Install: pip install mypy (or uv add --dev mypy)\n"; \
	else \
		printf "  \033[36m[2/3] Mypy type checking...\033[0m\n"; \
		if "$$MYPY" . ; then \
			printf "  \033[32mOK\033[0m    mypy passed\n"; \
		else \
			HAS_ERRORS=1; \
		fi; \
	fi; \
	\
	printf "  \033[36m[3/3] Running tests...\033[0m\n"; \
	if command -v $(firstword $(TEST_CMD)) >/dev/null 2>&1 || ( [ -n "$$VENV_BIN" ] && [ -x "$$VENV_BIN/$(firstword $(TEST_CMD))" ] ); then \
		CMD=$$( [ -n "$$VENV_BIN" ] && [ -x "$$VENV_BIN/$(firstword $(TEST_CMD))" ] && echo "$$VENV_BIN/$(TEST_CMD)" || echo "$(TEST_CMD)" ); \
		$$CMD || HAS_ERRORS=1; \
	else \
		printf "  \033[2mNo test runner found ($(TEST_CMD)). Customize TEST_CMD in Makefile.\033[0m\n"; \
	fi; \
	\
	if [ "$$HAS_ERRORS" -ne 0 ]; then \
		printf "\n  \033[31mFAIL\033[0m  Code quality checks failed.\n"; \
		exit 1; \
	fi; \
	printf "\n  \033[32mOK\033[0m    All checks passed.\n"
	@$(NEXT)

# Next 1: make test          Run the test suite
# Next 2: git status -sb     Check modified files
demo:
	@echo "Demo görevi tamamlandı."
	@$(NEXT)
