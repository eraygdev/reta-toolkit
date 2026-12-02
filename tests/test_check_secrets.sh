#!/usr/bin/env bash

test_check_secrets_requires_retasign() {
    echo ".env" > .gitignore
    echo "print('hello')" > app.py

    run_capture env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" check-secrets
    assert_eq "1" "$CAPTURED_RC" "expected exit 1 without .retasign"
    assert_contains "$CAPTURED_OUT" "reta init"
}

test_check_secrets_clean_repo_exits_0() {
    write_retasign
    echo ".env" > .gitignore
    echo "print('hello')" > app.py

    assert_exit_code 0 env RETA_INTERNAL=1 "$RETA_BIN" check-secrets
}

test_check_secrets_detects_leaked_key_exits_1() {
    write_retasign
    echo ".env" > .gitignore
    local p1="sk-proj-"
    local p2="abcdefghijklmnopqrstuvwxyz1234"
    echo "API_KEY = \"${p1}${p2}\"" > app.py

    run_capture env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" check-secrets
    assert_eq "1" "$CAPTURED_RC" "expected exit 1 on leaked key"
    assert_contains "$CAPTURED_OUT" "app.py:1"
    assert_contains "$CAPTURED_OUT" "OpenAI API key"
}

test_check_secrets_respects_ignore_marker() {
    write_retasign
    echo ".env" > .gitignore
    local p1="AKIA"
    local p2="IOSFODNN7EXAMPLE"
    echo "KEY = \"${p1}${p2}\"  # check-secrets: ignore" > app.py

    assert_exit_code 0 env RETA_INTERNAL=1 "$RETA_BIN" check-secrets
}

test_check_secrets_skips_env_example() {
    write_retasign
    echo ".env" > .gitignore
    local p1="AIza"
    local p2="SyDummyKeyForExampleTemplate1234567890"
    echo "GEMINI_API_KEY=${p1}${p2}" > .env.example

    assert_exit_code 0 env RETA_INTERNAL=1 "$RETA_BIN" check-secrets
}

test_check_secrets_warns_when_env_missing_from_gitignore() {
    write_retasign
    echo "node_modules/" > .gitignore
    echo "print('ok')" > app.py

    run_capture env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" check-secrets
    assert_eq "0" "$CAPTURED_RC" "warning alone should exit 0"
    assert_contains "$CAPTURED_OUT" "WARN"
    assert_contains "$CAPTURED_OUT" ".env is not listed in .gitignore"
}

test_check_secrets_fails_when_env_tracked_by_git() {
    command -v git >/dev/null 2>&1 || return 0

    write_retasign
    init_git_repo
    echo ".env" > .gitignore
    echo "SECRET=123" > .env
    git add -f .env

    run_capture env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" check-secrets
    assert_eq "1" "$CAPTURED_RC" "expected exit 1 when .env is tracked in git"
    assert_contains "$CAPTURED_OUT" "Sensitive file(s) tracked by git"
}

run_test "check-secrets requires .retasign"               test_check_secrets_requires_retasign
run_test "check-secrets passes on clean project"        test_check_secrets_clean_repo_exits_0
run_test "check-secrets catches hardcoded secret"      test_check_secrets_detects_leaked_key_exits_1
run_test "check-secrets honors inline ignore marker"   test_check_secrets_respects_ignore_marker
run_test "check-secrets ignores .env.example"          test_check_secrets_skips_env_example
run_test "check-secrets warns on missing .gitignore"   test_check_secrets_warns_when_env_missing_from_gitignore
run_test "check-secrets fails on tracked .env in git"  test_check_secrets_fails_when_env_tracked_by_git