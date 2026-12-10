#!/usr/bin/env bash
# ===========================================================================
# reta / lib/check.sh
# Shared quality & test runner (ruff, mypy, TEST_CMD) with Docker awareness.
# Path: ~/.reta/lib/check.sh
# ===========================================================================

set -o pipefail

USE_COLOR=0
DOCKER_COLOR_ARGS=()
if [ -z "${NO_COLOR:-}" ] && { [ -t 1 ] || [ -n "${FORCE_COLOR:-}" ] || [ -n "${CLICOLOR_FORCE:-}" ]; }; then
    USE_COLOR=1
    C_DIM=$'\033[2m'
    C_GREEN=$'\033[32m'
    C_RED=$'\033[31m'
    C_YELLOW=$'\033[1;33m'
    C_CYAN=$'\033[36m'
    C_RESET=$'\033[0m'
    DOCKER_COLOR_ARGS=(
        -e "FORCE_COLOR=1"
        -e "CLICOLOR_FORCE=1"
        -e "MYPY_FORCE_COLOR=1"
        -e "PY_COLORS=1"
        -e "TERM=${TERM:-xterm-256color}"
    )
else
    C_DIM=""
    C_GREEN=""
    C_RED=""
    C_YELLOW=""
    C_CYAN=""
    C_RESET=""
    if [ -n "${NO_COLOR:-}" ]; then
        DOCKER_COLOR_ARGS=(-e "NO_COLOR=${NO_COLOR}")
    fi
fi

run_with_color() {
    if [ "$USE_COLOR" -eq 1 ]; then
        FORCE_COLOR=1 CLICOLOR_FORCE=1 MYPY_FORCE_COLOR=1 PY_COLORS=1 "$@"
    else
        "$@"
    fi
}

TEST_CMD="${RETA_TEST_CMD:-}"
SERVICE_NAME=""
IS_TEST_ONLY=0
VENV_BIN=""
HAS_COMPOSE_FILE=0
DOCKER_STATUS=""
RUNNING_CIDS=""
HAS_ERRORS=0
CHECKS_RAN=0

print_usage() {
    echo "Usage: check.sh [--test-only] [--test-cmd CMD] [--service NAME]"
}

parse_args() {
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --test-cmd)
                [ "$#" -ge 2 ] || { echo "Error: --test-cmd requires a value" >&2; exit 2; }
                TEST_CMD="$2"
                shift 2
                ;;
            --service)
                [ "$#" -ge 2 ] || { echo "Error: --service requires a value" >&2; exit 2; }
                SERVICE_NAME="$2"
                shift 2
                ;;
            --test-only)
                IS_TEST_ONLY=1
                shift
                ;;
            -h|--help)
                print_usage
                exit 0
                ;;
            *)
                echo "Error: unknown option '$1'" >&2
                exit 2
                ;;
        esac
    done

    if [ -z "$TEST_CMD" ]; then
        if [ -f "tests/run.sh" ]; then
            TEST_CMD="bash tests/run.sh"
        else
            TEST_CMD="pytest"
        fi
    fi
}

detect_environment() {
    if [ -n "${VIRTUAL_ENV:-}" ] && [ -d "${VIRTUAL_ENV}/bin" ]; then
        VENV_BIN="${VIRTUAL_ENV}/bin"
    elif [ -d ".venv/bin" ]; then
        VENV_BIN=".venv/bin"
    elif [ -d "venv/bin" ]; then
        VENV_BIN="venv/bin"
    fi

    if [ -f docker-compose.yml ] || [ -f docker-compose.yaml ] || [ -f compose.yml ] || [ -f compose.yaml ]; then
        HAS_COMPOSE_FILE=1
    fi

    if [ "$HAS_COMPOSE_FILE" -ne 1 ]; then
        return 0
    fi

    if ! command -v docker >/dev/null 2>&1; then
        DOCKER_STATUS="no-docker"
        return 0
    fi

    if ! docker info >/dev/null 2>&1; then
        DOCKER_STATUS="daemon-down"
        return 0
    fi

    local compose_cmd="docker-compose"
    if docker compose version >/dev/null 2>&1; then
        compose_cmd="docker compose"
    fi

    local -a compose_arr
    read -r -a compose_arr <<< "$compose_cmd"

    local candidates
    if [ -n "$SERVICE_NAME" ]; then
        candidates=$("${compose_arr[@]}" ps -q "$SERVICE_NAME" 2>/dev/null)
    else
        candidates=$("${compose_arr[@]}" ps -q 2>/dev/null)
    fi

    local cid
    for cid in $candidates; do
        if [ "$(docker inspect -f '{{.State.Running}}' "$cid" 2>/dev/null)" = "true" ]; then
            RUNNING_CIDS="$RUNNING_CIDS $cid"
        fi
    done

    if [ -z "$RUNNING_CIDS" ]; then
        DOCKER_STATUS="no-containers"
    else
        DOCKER_STATUS="running"
    fi
}

find_host_tool() {
    local tool_name="$1"
    if [ -n "$VENV_BIN" ] && [ -x "$VENV_BIN/$tool_name" ]; then
        echo "$VENV_BIN/$tool_name"
        return 0
    fi
    command -v "$tool_name" 2>/dev/null || true
}

find_container_tool() {
    local tool_name="$1"
    local cid cand
    for cid in $RUNNING_CIDS; do
        cand=$(docker exec "$cid" sh -c 'command -v "$1" 2>/dev/null || ([ -x ".venv/bin/$1" ] && echo ".venv/bin/$1") || ([ -x "venv/bin/$1" ] && echo "venv/bin/$1")' _ "$tool_name" 2>/dev/null)
        if [ -n "$cand" ]; then
            echo "$cid|$cand"
            return 0
        fi
    done
    return 1
}

warn_missing_tool() {
    local tool_name="$1"
    local install_hint="$2"
    case "$DOCKER_STATUS" in
        daemon-down)
            printf "  %sWARN%s  %s not found on host (Docker is not running; start Docker and run 'make up' to check container).\n" "$C_YELLOW" "$C_RESET" "$tool_name"
            ;;
        no-containers)
            printf "  %sWARN%s  %s not found on host (no running Docker containers; run 'make up' to check container).\n" "$C_YELLOW" "$C_RESET" "$tool_name"
            ;;
        running)
            printf "  %sWARN%s  %s not found on host or in running container(s). Install: %s\n" "$C_YELLOW" "$C_RESET" "$tool_name" "$install_hint"
            ;;
        *)
            printf "  %sWARN%s  %s not found. Install: %s\n" "$C_YELLOW" "$C_RESET" "$tool_name" "$install_hint"
            ;;
    esac
}

run_ruff() {
    local ruff_bin ruff_cid=""
    ruff_bin=$(find_host_tool "ruff")

    if [ -z "$ruff_bin" ] && [ -n "$RUNNING_CIDS" ]; then
        local match
        if match=$(find_container_tool "ruff"); then
            ruff_cid="${match%%|*}"
            ruff_bin="${match#*|}"
        fi
    fi

    if [ -z "$ruff_bin" ]; then
        warn_missing_tool "ruff" "pip install ruff (or uv add --dev ruff)"
        return 0
    fi

    CHECKS_RAN=$((CHECKS_RAN + 1))
    local check_ok=1
    if [ -n "$ruff_cid" ]; then
        printf "  %s[1/3] Ruff check & format (container)...%s\n" "$C_CYAN" "$C_RESET"
        if ! docker exec "${DOCKER_COLOR_ARGS[@]}" "$ruff_cid" "$ruff_bin" check . || ! docker exec "${DOCKER_COLOR_ARGS[@]}" "$ruff_cid" "$ruff_bin" format --check .; then
            check_ok=0
        fi
    else
        printf "  %s[1/3] Ruff check & format...%s\n" "$C_CYAN" "$C_RESET"
        if ! run_with_color "$ruff_bin" check . || ! run_with_color "$ruff_bin" format --check .; then
            check_ok=0
        fi
    fi

    if [ "$check_ok" -eq 1 ]; then
        printf "  %sOK%s    ruff passed\n" "$C_GREEN" "$C_RESET"
        return 0
    fi

    if [ ! -t 0 ]; then
        HAS_ERRORS=1
        return 0
    fi

    printf "\n  %sApply automatic fixes? [y/N]%s " "$C_YELLOW" "$C_RESET"
    local ans
    read -r ans
    case "$ans" in
        [yY]|[yY][eE][sS])
            if [ -n "$ruff_cid" ]; then
                docker exec "${DOCKER_COLOR_ARGS[@]}" "$ruff_cid" "$ruff_bin" check --fix . && docker exec "${DOCKER_COLOR_ARGS[@]}" "$ruff_cid" "$ruff_bin" format . && \
                    printf "  %sOK%s    ruff fixes applied\n" "$C_GREEN" "$C_RESET" || HAS_ERRORS=1
            else
                run_with_color "$ruff_bin" check --fix . && run_with_color "$ruff_bin" format . && \
                    printf "  %sOK%s    ruff fixes applied\n" "$C_GREEN" "$C_RESET" || HAS_ERRORS=1
            fi
            ;;
        *)
            printf "  %sSkipped automatic fixes.%s\n" "$C_DIM" "$C_RESET"
            HAS_ERRORS=1
            ;;
    esac
}

run_mypy() {
    local mypy_bin mypy_cid=""
    mypy_bin=$(find_host_tool "mypy")

    if [ -z "$mypy_bin" ] && [ -n "$RUNNING_CIDS" ]; then
        local match
        if match=$(find_container_tool "mypy"); then
            mypy_cid="${match%%|*}"
            mypy_bin="${match#*|}"
        fi
    fi

    if [ -z "$mypy_bin" ]; then
        warn_missing_tool "mypy" "pip install mypy (or uv add --dev mypy)"
        return 0
    fi

    CHECKS_RAN=$((CHECKS_RAN + 1))
    if [ -n "$mypy_cid" ]; then
        printf "  %s[2/3] Mypy type check (container)...%s\n" "$C_CYAN" "$C_RESET"
        if docker exec "${DOCKER_COLOR_ARGS[@]}" "$mypy_cid" "$mypy_bin" .; then
            printf "  %sOK%s    mypy passed\n" "$C_GREEN" "$C_RESET"
        else
            HAS_ERRORS=1
        fi
    else
        printf "  %s[2/3] Mypy type check...%s\n" "$C_CYAN" "$C_RESET"
        if run_with_color "$mypy_bin" .; then
            printf "  %sOK%s    mypy passed\n" "$C_GREEN" "$C_RESET"
        else
            HAS_ERRORS=1
        fi
    fi
}

host_supports_test_cmd() {
    local host_bin="$1"
    local arg1="${2:-}"
    local arg2="${3:-}"
    if [ "$arg1" = "-m" ] && [ -n "$arg2" ]; then
        case "$(basename "$host_bin")" in
            python|python3|python3.*)
                "$host_bin" -c "import importlib.util, sys; sys.exit(0 if importlib.util.find_spec(sys.argv[1]) else 1)" "$arg2" 2>/dev/null
                return $?
                ;;
        esac
    fi
    return 0
}

find_container_test_runner() {
    local test_bin="$1"
    local arg1="${2:-}"
    local arg2="${3:-}"
    local cid
    for cid in $RUNNING_CIDS; do
        if docker exec "$cid" sh -c '
            bin="$1"; a1="$2"; a2="$3"
            found=$(command -v "$bin" 2>/dev/null || ([ -x ".venv/bin/$bin" ] && echo ".venv/bin/$bin") || ([ -x "venv/bin/$bin" ] && echo "venv/bin/$bin"))
            [ -n "$found" ] || exit 1
            if [ "$a1" = "-m" ] && [ -n "$a2" ]; then
                case "$(basename "$found")" in
                    python|python3|python3.*)
                        "$found" -c "import importlib.util, sys; sys.exit(0 if importlib.util.find_spec(sys.argv[1]) else 1)" "$a2" 2>/dev/null || exit 1
                        ;;
                esac
            fi
        ' _ "$test_bin" "$arg1" "$arg2" 2>/dev/null; then
            echo "$cid"
            return 0
        fi
    done
    return 1
}

run_tests() {
    if [ "$IS_TEST_ONLY" -eq 0 ]; then
        printf "  %s[3/3] Running tests...%s\n" "$C_CYAN" "$C_RESET"
    fi

    local -a test_parts=()
    if command -v python3 >/dev/null 2>&1; then
        while IFS= read -r line; do
            [ -n "$line" ] && test_parts+=("$line")
        done < <(python3 -c 'import shlex,sys
for a in shlex.split(sys.argv[1]): print(a)' "$TEST_CMD" 2>/dev/null || true)
    fi
    if [ "${#test_parts[@]}" -eq 0 ]; then
        read -r -a test_parts <<< "$TEST_CMD"
    fi
    local test_bin="${test_parts[0]}"
    local arg1="${test_parts[1]:-}"
    local arg2="${test_parts[2]:-}"

    local host_bin
    host_bin=$(find_host_tool "$test_bin")
    if [ -n "$host_bin" ] && host_supports_test_cmd "$host_bin" "$arg1" "$arg2"; then
        CHECKS_RAN=$((CHECKS_RAN + 1))
        test_parts[0]="$host_bin"
        if ! run_with_color "${test_parts[@]}"; then
            HAS_ERRORS=1
        fi
        return 0
    fi

    if [ -n "$RUNNING_CIDS" ]; then
        local test_cid
        if test_cid=$(find_container_test_runner "$test_bin" "$arg1" "$arg2"); then
            CHECKS_RAN=$((CHECKS_RAN + 1))
            if ! docker exec "${DOCKER_COLOR_ARGS[@]}" "$test_cid" sh -c 'PATH=".venv/bin:venv/bin:$PATH"; exec "$@"' _ "${test_parts[@]}"; then
                HAS_ERRORS=1
            fi
            return 0
        fi
    fi

    case "$DOCKER_STATUS" in
        daemon-down)
            printf "  %sWARN%s  Test runner (%s) not found on host (Docker is not running).\n" "$C_YELLOW" "$C_RESET" "$test_bin"
            HAS_ERRORS=1
            ;;
        no-containers)
            printf "  %sWARN%s  Test runner (%s) not found on host (run 'make up' to check container).\n" "$C_YELLOW" "$C_RESET" "$test_bin"
            HAS_ERRORS=1
            ;;
        *)
            printf "  %sNo test runner found (%s). Customize TEST_CMD in Makefile.%s\n" "$C_DIM" "$TEST_CMD" "$C_RESET"
            [ "$IS_TEST_ONLY" -eq 1 ] && HAS_ERRORS=1
            ;;
    esac
}

main() {
    parse_args "$@"
    detect_environment

    if [ "$IS_TEST_ONLY" -eq 1 ]; then
        run_tests
        exit "$HAS_ERRORS"
    fi

    echo "Running code quality checks..."
    run_ruff
    run_mypy
    run_tests

    if [ "$CHECKS_RAN" -eq 0 ]; then
        printf "\n  %sFAIL%s  No checks or tests could run (missing tools or stopped containers).\n" "$C_RED" "$C_RESET"
        exit 1
    fi

    if [ "$HAS_ERRORS" -ne 0 ]; then
        printf "\n  %sFAIL%s  Code quality checks failed.\n" "$C_RED" "$C_RESET"
        exit 1
    fi

    printf "\n  %sOK%s    All checks passed.\n" "$C_GREEN" "$C_RESET"
}

main "$@"