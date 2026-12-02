#!/usr/bin/env bash
# Tests for `reta env`.

test_env_requires_retasign() {
    echo "APP_KEY=abc" > .env.example
    echo "APP_KEY=abc" > .env

    run_capture env NO_COLOR=1 "$RETA_BIN" env check
    assert_eq "1" "$CAPTURED_RC" "reta env must require .retasign"
    assert_contains "$CAPTURED_OUT" "reta init"
}

test_env_check_missing_key_exits_1() {
    write_retasign
    cat > .env.example <<'EOF'
APP_KEY=abc
MISSING_KEY=xyz
EOF
    echo "APP_KEY=abc" > .env

    assert_exit_code 1 "$RETA_BIN" env check
}

test_env_check_in_sync_exits_0() {
    write_retasign
    echo "APP_KEY=abc" > .env.example
    echo "APP_KEY=abc" > .env

    assert_exit_code 0 "$RETA_BIN" env check
}

test_env_check_missing_files_exits_1() {
    write_retasign
    assert_exit_code 1 "$RETA_BIN" env check
}

test_env_diff_detects_extra_keys() {
    write_retasign
    echo "APP_KEY=abc" > .env.example
    printf "APP_KEY=abc\nEXTRA=value\n" > .env

    run_capture "$RETA_BIN" env diff
    assert_eq "1" "$CAPTURED_RC" "expected exit 1 when keys differ"
    assert_contains "$CAPTURED_OUT" "EXTRA"
}

test_env_sync_appends_missing_and_preserves_existing() {
    write_retasign
    cat > .env.example <<'EOF'
APP_KEY=GENERATE_SECRET
REDIS_URL=redis://localhost:6379/0
JWT_SECRET=GENERATE_SECRET
EOF
    echo "APP_KEY=keep_existing_value" > .env

    NO_COLOR=1 "$RETA_BIN" env sync >/dev/null
    local content jwt
    content=$(cat .env)
    assert_contains "$content" "APP_KEY=keep_existing_value"
    assert_contains "$content" "REDIS_URL=redis://localhost:6379/0"
    assert_not_contains "$content" "GENERATE_SECRET"

    jwt=$(grep '^JWT_SECRET=' .env | cut -d= -f2)
    assert_eq "64" "${#jwt}" "JWT_SECRET should be 64 hex chars"
}

test_env_sync_dry_run_does_not_modify() {
    write_retasign
    printf "APP_KEY=abc\nNEW_KEY=xyz\n" > .env.example
    echo "APP_KEY=abc" > .env

    local out
    out=$(NO_COLOR=1 "$RETA_BIN" env sync --dry-run)
    assert_contains "$out" "NEW_KEY=xyz"
    assert_not_contains "$(cat .env)" "NEW_KEY"
}

test_env_sync_handles_inline_comments_and_quotes() {
    write_retasign
    cat > .env.example <<'EOF'
APP_KEY=abc
EMPTY_WITH_COMMENT= # fill later
QUOTED_VAL="hello world"
EOF
    echo "APP_KEY=abc" > .env

    NO_COLOR=1 "$RETA_BIN" env sync </dev/null >/dev/null
    local content
    content=$(cat .env)
    assert_contains "$content" 'QUOTED_VAL="hello world"'
    assert_contains "$content" "EMPTY_WITH_COMMENT="
    assert_not_contains "$content" "# fill later"
}

run_test "reta env requires .retasign"                 test_env_requires_retasign
run_test "reta env check exits 1 when missing"      test_env_check_missing_key_exits_1
run_test "reta env check exits 0 when in sync"      test_env_check_in_sync_exits_0
run_test "reta env check exits 1 when no files"     test_env_check_missing_files_exits_1
run_test "reta env diff detects extra keys"         test_env_diff_detects_extra_keys
run_test "reta env sync appends missing keys"       test_env_sync_appends_missing_and_preserves_existing
run_test "reta env sync --dry-run keeps original"   test_env_sync_dry_run_does_not_modify
run_test "reta env sync handles comments & quotes"  test_env_sync_handles_inline_comments_and_quotes