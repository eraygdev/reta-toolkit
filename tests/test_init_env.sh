#!/usr/bin/env bash
# Tests for `reta init-env`.

test_init_env_requires_retasign() {
    echo "APP_KEY=GENERATE_SECRET" > .env.example

    run_capture env NO_COLOR=1 "$RETA_BIN" init-env
    assert_eq "1" "$CAPTURED_RC" "reta init-env must require .retasign"
    assert_contains "$CAPTURED_OUT" "reta init"
    assert_file_not_exists .env
}

test_init_env_generates_secrets() {
    write_retasign
    printf "APP_KEY=GENERATE_SECRET\nJWT_SECRET=GENERATE_SECRET\n" > .env.example

    "$RETA_BIN" init-env >/dev/null
    assert_file_exists .env
    assert_not_contains "$(cat .env)" "GENERATE_SECRET"

    local key
    key=$(grep '^APP_KEY=' .env | cut -d= -f2)
    assert_eq "64" "${#key}" "APP_KEY should be 64 hex chars"
}

test_init_env_refuses_overwrite() {
    write_retasign
    echo "APP_KEY=x" > .env.example
    echo "APP_KEY=existing" > .env

    assert_exit_code 1 "$RETA_BIN" init-env
    assert_eq "APP_KEY=existing" "$(cat .env)"
}

test_init_env_force_overwrites() {
    write_retasign
    echo "APP_KEY=x" > .env.example
    echo "APP_KEY=existing" > .env

    "$RETA_BIN" init-env --force >/dev/null
    assert_not_contains "$(cat .env)" "existing"
    assert_eq "APP_KEY=x" "$(cat .env)"
}

test_init_env_missing_template() {
    write_retasign
    assert_exit_code 1 "$RETA_BIN" init-env
}

run_test "reta init-env requires .retasign"   test_init_env_requires_retasign
run_test "reta init-env generates secrets"    test_init_env_generates_secrets
run_test "reta init-env refuses overwrite"    test_init_env_refuses_overwrite
run_test "reta init-env --force overwrites"   test_init_env_force_overwrites
run_test "reta init-env missing template"     test_init_env_missing_template