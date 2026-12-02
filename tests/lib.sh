#!/usr/bin/env bash
# Single source of truth: reuse the shared Bash test harness from lib/test.sh
# and provide reta-specific test fixtures for tests/test_*.sh.

# shellcheck source=../lib/test.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/lib/test.sh"

CAPTURED_OUT=""
CAPTURED_RC=0

run_capture() {
    set +e
    CAPTURED_OUT=$("$@" 2>&1)
    CAPTURED_RC=$?
    set -e
    return 0
}

setup_fake_home() {
    local dir="${1:-fakehome}"
    mkdir -p "$dir"
    ln -sfn "$RETA_ROOT" "$dir/.reta"
}

write_retasign() {
    local dir="${1:-.}"
    local sig="${2:-RETA*rid111111111111r}"
    mkdir -p "$dir"
    echo "$sig" > "$dir/.retasign"
}

init_git_repo() {
    git init -q
    git config user.email "test@example.com"
    git config user.name "Test"
}