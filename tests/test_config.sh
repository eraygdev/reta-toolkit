#!/usr/bin/env bash
# Tests for `reta config` and hint toggling.

test_config_defaults_and_set_hints() {
    mkdir -p fakehome
    assert_eq "hints=on" "$(HOME="$PWD/fakehome" "$RETA_BIN" config hints)"

    HOME="$PWD/fakehome" "$RETA_BIN" config hints off >/dev/null
    assert_eq "hints=off" "$(HOME="$PWD/fakehome" "$RETA_BIN" config hints)"
}

test_config_reset_restores_defaults() {
    mkdir -p fakehome
    HOME="$PWD/fakehome" "$RETA_BIN" config hints off >/dev/null
    assert_file_exists fakehome/.config/reta/config

    HOME="$PWD/fakehome" "$RETA_BIN" config --reset >/dev/null
    assert_file_not_exists fakehome/.config/reta/config
    assert_eq "hints=on" "$(HOME="$PWD/fakehome" "$RETA_BIN" config hints)"
}

test_config_rejects_unknown_key_and_invalid_value() {
    mkdir -p fakehome
    local spec code key val
    for spec in "1:unknown_key:" "2:hints:invalid" "2:search-depth:0" "2:search-depth:abc"; do
        IFS=: read -r code key val <<<"$spec"
        if [ -n "$val" ]; then
            assert_exit_code "$code" env HOME="$PWD/fakehome" "$RETA_BIN" config "$key" "$val"
        else
            assert_exit_code "$code" env HOME="$PWD/fakehome" "$RETA_BIN" config "$key"
        fi
    done
}

test_config_hints_off_suppresses_next_steps() {
    mkdir -p fakehome
    write_retasign
    HOME="$PWD/fakehome" "$RETA_BIN" config hints off >/dev/null
    echo "APP_KEY=abc" > .env.example
    echo "APP_KEY=abc" > .env

    local out
    out=$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" env check)
    assert_not_contains "$out" "Next steps:"
}

test_config_learn_mode_toggle() {
    mkdir -p fakehome
    assert_eq "learn=off" "$(HOME="$PWD/fakehome" "$RETA_BIN" config learn)"

    HOME="$PWD/fakehome" "$RETA_BIN" config learn on >/dev/null
    assert_eq "learn=on" "$(HOME="$PWD/fakehome" "$RETA_BIN" config learn)"

    HOME="$PWD/fakehome" "$RETA_BIN" config --reset >/dev/null
    assert_eq "learn=off" "$(HOME="$PWD/fakehome" "$RETA_BIN" config learn)"
}

test_config_search_depth_setting() {
    mkdir -p fakehome
    local out
    out=$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config search-depth)
    assert_contains "$out" "search-depth=4"
    assert_contains "$out" "recommended: 4"

    HOME="$PWD/fakehome" "$RETA_BIN" config search-depth 6 >/dev/null
    assert_contains "$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config search-depth)" "search-depth=6"
    assert_contains "$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config)" "recommended: 4"
}

test_config_agents_settings() {
    mkdir -p fakehome
    assert_eq "agents-file=AGENTS.md" "$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config agents-file)"

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-file CLAUDE.md >/dev/null
    assert_eq "agents-file=CLAUDE.md" "$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config agents-file)"

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-file "" >/dev/null
    local out
    out=$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config agents-file)
    assert_contains "$out" "agents-file="
    assert_contains "$out" "disabled"

    echo "# Prompt" > prompt.md
    HOME="$PWD/fakehome" "$RETA_BIN" config agents-template prompt.md >/dev/null
    assert_contains "$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config agents-template)" "agents-template=$PWD/prompt.md"

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-template "" >/dev/null
    assert_contains "$(NO_COLOR=1 HOME="$PWD/fakehome" "$RETA_BIN" config agents-template)" "empty"
}

run_test "reta config reads and updates hints"         test_config_defaults_and_set_hints
run_test "reta config reads and updates learn mode"    test_config_learn_mode_toggle
run_test "reta config manages search-depth"            test_config_search_depth_setting
run_test "reta config manages agents-file & template"  test_config_agents_settings
run_test "reta config --reset restores defaults"       test_config_reset_restores_defaults
run_test "reta config rejects unknown key/value"       test_config_rejects_unknown_key_and_invalid_value
run_test "reta config hints off suppresses Next steps" test_config_hints_off_suppresses_next_steps