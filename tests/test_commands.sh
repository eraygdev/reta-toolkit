#!/usr/bin/env bash
# Smoke and integration tests for Go reta subcommands.

test_all_subcommands_support_help() {
    local name out
    for name in init init-env env config hook update uninstall clean search c apply adopt-makefile port completion shell-init doctor; do
        out=$(NO_COLOR=1 "$RETA_BIN" help "$name" 2>&1)
        if [ -z "$out" ]; then
            echo "    expected non-empty help output for $name"
            return 1
        fi
    done
}

test_internal_commands_blocked_for_direct_cli() {
    unset RETA_INTERNAL
    local spec cmd hint
    for spec in "export:make export" "check-secrets:make check-secrets"; do
        IFS=: read -r cmd hint <<<"$spec"
        run_capture env NO_COLOR=1 "$RETA_BIN" "$cmd"
        assert_eq "1" "$CAPTURED_RC" "direct 'reta $cmd' must fail"
        assert_contains "$CAPTURED_OUT" "$hint"
    done
}

test_hook_works_without_makefile_and_blocks_staged_secret() {
    command -v git >/dev/null 2>&1 || return 0
    setup_fake_home
    init_git_repo
    write_retasign

    echo ".env" > .gitignore
    echo "print('ok')" > app.py
    git add .gitignore app.py

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" hook install >/dev/null
    assert_file_exists .git/hooks/pre-commit

    local status_out
    status_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" hook status)
    assert_contains "$status_out" "Active"

    HOME="$PWD/fakehome" git commit -q -m "clean commit"

    local p1="sk-proj-"
    local p2="abcdefghijklmnopqrstuvwxyz1234"
    echo "KEY = \"${p1}${p2}\"" > secret_unstaged.py
    echo "print('clean')" > clean2.py
    git add clean2.py
    HOME="$PWD/fakehome" git commit -q -m "clean staged commit"

    git add secret_unstaged.py
    assert_exit_code 1 env HOME="$PWD/fakehome" git commit -q -m "should fail"

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" hook remove >/dev/null
    assert_file_not_exists .git/hooks/pre-commit
}

test_search_filters_dead_dirs_and_jumps() {
    mkdir -p fakehome valid_proj not_a_proj deleted_proj
    write_retasign valid_proj
    rmdir deleted_proj

    mkdir -p fakehome/.config/reta
    cat > fakehome/.config/reta/projects.txt <<EOF
$PWD/valid_proj
$PWD/not_a_proj
$PWD/deleted_proj
EOF

    local out
    out=$(printf "n\n" | HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" search valid_proj)
    assert_contains "$out" "Jumping to"
    assert_file_exists fakehome/.cache/reta/last_path
    assert_eq "$PWD/valid_proj" "$(cat fakehome/.cache/reta/last_path)"

    local reg
    reg=$(cat fakehome/.config/reta/projects.txt)
    assert_contains "$reg" "valid_proj"
    assert_not_contains "$reg" "not_a_proj"
    assert_not_contains "$reg" "deleted_proj"
}

test_search_prompts_to_add_missing_signature() {
    mkdir -p fakehome missing_sig_proj fakehome/.config/reta
    echo "$PWD/missing_sig_proj" > fakehome/.config/reta/projects.txt

    printf "y\nq\n" | HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" search >/dev/null 2>&1
    assert_file_exists missing_sig_proj/.retasign
    assert_contains "$(cat fakehome/.config/reta/projects.txt)" "missing_sig_proj"
}

test_search_discovers_depth_and_handles_name_collision() {
    mkdir -p fakehome/a/b/c/d/deep_proj fakehome/team1/app fakehome/team2/app
    write_retasign fakehome/team1/app "RETA*rid222222222222r"
    write_retasign fakehome/team2/app "RETA*rid333333333333r"
    write_retasign fakehome/a/b/c/d/deep_proj "RETA*rid444444444444r"

    local list_out
    list_out=$(printf "q\n" | HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" search 2>&1)
    assert_contains "$list_out" "apprid222222222222r"
    assert_contains "$list_out" "apprid333333333333r"
    assert_not_contains "$list_out" "deep_proj"
    assert_contains "$list_out" "reta config search-depth"

    local jump_out
    jump_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" search app)
    assert_contains "$jump_out" "Jumping to"
    assert_eq "$PWD/fakehome/team1/app" "$(cat fakehome/.cache/reta/last_path)"

    HOME="$PWD/fakehome" "$RETA_BIN" config search-depth 5 >/dev/null
    jump_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" search deep_proj)
    assert_contains "$jump_out" "Jumping to"
    assert_eq "$PWD/fakehome/a/b/c/d/deep_proj" "$(cat fakehome/.cache/reta/last_path)"
}

test_init_env_non_tty_handles_empty_keys() {
    write_retasign
    cat > .env.example <<'EOF'
APP_KEY=GENERATE_SECRET # auto
EMPTY_KEY=
export STATIC_VAR=hello
EOF

    NO_COLOR=1 "$RETA_BIN" init-env </dev/null >/dev/null
    assert_file_exists .env

    local content
    content=$(cat .env)
    assert_not_contains "$content" "GENERATE_SECRET"
    assert_contains "$content" "EMPTY_KEY="
    assert_contains "$content" "export STATIC_VAR=hello"
}

test_doctor_runs_without_installed_home_reta() {
    mkdir -p fakehome
    run_capture env HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" doctor
    assert_contains "$CAPTURED_OUT" "Summary:"
    assert_contains "$CAPTURED_OUT" "~/.reta missing"
}

test_uninstall_cleans_symlinks_and_completions() {
    mkdir -p fakehome/.local/bin fakehome/.local/share/bash-completion/completions fakehome/.zfunc
    ln -sfn "$RETA_ROOT" fakehome/.reta
    cp "$RETA_BIN" fakehome/.local/bin/reta
    touch fakehome/.local/share/bash-completion/completions/reta
    touch fakehome/.zfunc/_reta

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" uninstall -y >/dev/null
    for p in fakehome/.local/bin/reta fakehome/.local/share/bash-completion/completions/reta fakehome/.zfunc/_reta fakehome/.reta; do
        assert_file_not_exists "$p"
    done
}

test_hook_and_makefile_report_not_installed() {
    if command -v git >/dev/null 2>&1; then
        setup_fake_home
        init_git_repo
        write_retasign
        echo "print('ok')" > app.py
        git add app.py

        HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" hook install >/dev/null
        rm -f fakehome/.reta

        local git_dir clean_path
        git_dir="$(dirname "$(command -v git)")"
        clean_path="${git_dir}:/usr/bin:/bin"
        run_capture env PATH="$clean_path" HOME="$PWD/fakehome" git commit -q -m "should fail"

        assert_eq "1" "$CAPTURED_RC" "pre-commit should fail when ~/.reta is missing"
        assert_contains "$CAPTURED_OUT" "reta toolkit is not installed."
        assert_contains "$CAPTURED_OUT" "git clone https://github.com/eraygdev/reta-toolkit.git ~/.reta && ~/.reta/install.sh"
    fi

    if command -v make >/dev/null 2>&1; then
        mkdir -p fakehome_mk
        cp "$RETA_ROOT/templates/Makefile" Makefile

        run_capture env HOME="$PWD/fakehome_mk" make help
        if [ "$CAPTURED_RC" -eq 0 ]; then
            echo "    expected make to fail when ~/.reta is missing"
            return 1
        fi
        assert_contains "$CAPTURED_OUT" "reta toolkit is not installed."
        assert_contains "$CAPTURED_OUT" "curl -fsSL https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.sh | sh"

        run_capture env HOME="$PWD/fakehome_mk" make OS=Windows_NT help
        assert_contains "$CAPTURED_OUT" "irm https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.ps1 | iex"
    fi
}

test_hook_works_from_git_subdirectory() {
    command -v git >/dev/null 2>&1 || return 0
    setup_fake_home
    mkdir -p sub/nested
    git init -q
    write_retasign
    (
        cd sub/nested
        HOME="$PWD/../../fakehome" NO_COLOR=1 "$RETA_BIN" hook install >/dev/null
    )
    assert_file_exists .git/hooks/pre-commit

    local status_out
    status_out=$(cd sub/nested && HOME="$PWD/../../fakehome" NO_COLOR=1 "$RETA_BIN" hook status)
    assert_contains "$status_out" "Active"
}

test_next_macro_prints_steps_and_respects_hints() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home

    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)

# Next 1: make test          Run the test suite
# Next 2: git status -sb     Review status
demo:
	@echo "Demo finished."
	@$(NEXT)
EOF

    local out suppressed
    out=$(HOME="$PWD/fakehome" NO_COLOR=1 make demo)
    assert_contains "$out" "Demo finished."
    assert_contains "$out" "Next steps:"
    assert_contains "$out" "make test          Run the test suite"
    assert_contains "$out" "git status -sb     Review status"

    suppressed=$(HOME="$PWD/fakehome" RETA_HINTS=off NO_COLOR=1 make demo)
    assert_contains "$suppressed" "Demo finished."
    assert_not_contains "$suppressed" "Next steps:"
}

test_hidden_commands_not_in_reta_help() {
    local out hidden visible
    out=$(NO_COLOR=1 "$RETA_BIN" help)
    for hidden in "  check-secrets  " "  export  " "  hint  "; do
        assert_not_contains "$out" "$hidden"
    done
    for visible in "  init  " "  clean  "; do
        assert_contains "$out" "$visible"
    done
}

test_shared_test_library_runs() {
    cat > test_sample.sh <<'EOF'
#!/usr/bin/env bash
source "$RETA_ROOT/lib/test.sh"

test_example() {
    assert_eq "hello" "hello"
    assert_contains "alpha beta" "beta"
}

run_test "sample assertion test" test_example
report
EOF

    local out
    out=$(NO_COLOR=1 bash test_sample.sh)
    assert_contains "$out" "PASS  sample assertion test"
    assert_contains "$out" "1 passed"
}

test_shared_test_library_respects_force_and_no_color() {
    cat > test_color.sh <<'EOF'
#!/usr/bin/env bash
source "$RETA_ROOT/lib/test.sh"

test_pass() {
    assert_eq "1" "1"
}

run_test "color check" test_pass
report
EOF

    local forced disabled
    forced=$(NO_COLOR="" FORCE_COLOR=1 bash test_color.sh)
    assert_contains "$forced" $'\033[32m'

    disabled=$(NO_COLOR=1 FORCE_COLOR=1 bash test_color.sh)
    assert_not_contains "$disabled" $'\033[32m'
}

test_lazy_template_version_warning_on_reta_and_make() {
    setup_fake_home

    printf "RETA*rid123456789012r\ntemplate=0.1.0\n" > .retasign
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)

hi:  ## Say hello
	@echo "HI_OK"
EOF

    local reta_err
    reta_err=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" env check 2>&1 >/dev/null || true)
    assert_contains "$reta_err" "Note: Project template is v0.1.0"
    assert_contains "$reta_err" "reta init --update"

    if command -v make >/dev/null 2>&1; then
        local mk_out mk_err
        mk_err=$(mktemp)
        mk_out=$(HOME="$PWD/fakehome" NO_COLOR=1 make --no-print-directory hi 2>"$mk_err")
        assert_eq "HI_OK" "$mk_out" "make stdout must stay clean"
        assert_contains "$(cat "$mk_err")" "Note: Project template is v0.1.0"
        rm -f "$mk_err"
    fi

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . --update --no-backup >/dev/null
    local clean_err
    clean_err=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" doctor 2>&1 >/dev/null || true)
    assert_not_contains "$clean_err" "Note: Project template is"
}

test_base_mk_overrides_suppress_make_warnings() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home

    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)

clean-docker:  ## Custom docker cleanup
	@echo "CUSTOM_CLEAN_DOCKER"

check:  ## Custom check
	@echo "CUSTOM_CHECK"

test:  ## Custom test
	@echo "CUSTOM_TEST"
EOF

    local err_file out help_out
    err_file=$(mktemp)
    out=$(HOME="$PWD/fakehome" NO_COLOR=1 make --no-print-directory clean-docker check test 2>"$err_file")
    assert_eq "" "$(cat "$err_file")" "overriding base.mk targets must not emit make warnings"
    rm -f "$err_file"

    for item in "CUSTOM_CLEAN_DOCKER" "CUSTOM_CHECK" "CUSTOM_TEST"; do
        assert_contains "$out" "$item"
    done

    help_out=$(HOME="$PWD/fakehome" NO_COLOR=1 make --no-print-directory help)
    assert_not_contains "$help_out" "Safe docker prune"
    for item in "Custom docker cleanup" "Custom check" "Custom test"; do
        assert_contains "$help_out" "$item"
    done
}

test_check_sh_fails_when_no_tools_available() {
    local bash_bin
    bash_bin="$(command -v bash)"
    run_capture env PATH="/nonexistent" NO_COLOR=1 "$bash_bin" "$RETA_ROOT/lib/check.sh" --test-cmd nonexistent-pytest
    assert_eq "1" "$CAPTURED_RC" "check.sh must fail when no checks or tests can run"
    assert_contains "$CAPTURED_OUT" "No checks or tests could run"
    assert_not_contains "$CAPTURED_OUT" "All checks passed."
}

test_clip_set_show_list_rm() {
    mkdir -p fakehome
    echo "Initial prompt v1" > prompt.txt

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c set "test"="Write unit tests" --desc "Unit test prompt" >/dev/null
    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c set filep --file prompt.txt >/dev/null
    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c desc filep "Live file prompt" >/dev/null

    local bad_name
    for bad_name in "too_long_prompt_name" "export" "exports"; do
        assert_exit_code 2 env HOME="$PWD/fakehome" "$RETA_BIN" c set "${bad_name}=blocked"
    done

    local list_out verbose_out desc_out show_out
    list_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c list)
    for item in "test" "filep" "Unit test prompt" "Live file prompt"; do
        assert_contains "$list_out" "$item"
    done
    assert_not_contains "$list_out" "[file]"

    verbose_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c list -v)
    assert_contains "$verbose_out" "[file]"
    assert_contains "$verbose_out" "prompt.txt"

    desc_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c desc)
    assert_contains "$desc_out" "Unit test prompt"
    assert_not_contains "$desc_out" "[file]"

    show_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c show test)
    assert_eq "Write unit tests" "$show_out"

    echo "Updated prompt v2" > prompt.txt
    show_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c show filep)
    assert_eq "Updated prompt v2" "$show_out"

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" c rm test >/dev/null
    assert_exit_code 1 env HOME="$PWD/fakehome" "$RETA_BIN" c show test
}

test_makefile_uses_userprofile_when_home_unset() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home
    cp "$RETA_ROOT/templates/Makefile" Makefile

    local out
    out=$(env -u HOME USERPROFILE="$PWD/fakehome" make --no-print-directory help)
    assert_contains "$out" "Available targets:"
}

test_init_update_clean_after_fresh_init() {
    mkdir -p fakehome
    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . >/dev/null

    local out
    out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . --update)
    assert_contains "$out" "Makefile (already up to date)"
    assert_not_contains "$out" "WARN"
}

run_test "Makefile resolves USERPROFILE when HOME unset"   test_makefile_uses_userprofile_when_home_unset
test_wrapper_parity_smoke() {
    local shell_name comp_out
    for sub in "port --help" "port help" "clean --help" "clean -h"; do
        # shellcheck disable=SC2086
        assert_exit_code 0 env NO_COLOR=1 "$RETA_BIN" $sub
    done
    assert_exit_code 1 env NO_COLOR=1 "$RETA_BIN" port invalid-subcmd
    assert_exit_code 2 env NO_COLOR=1 "$RETA_BIN" clean --unknown
    assert_exit_code 0 env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" export --help
    assert_exit_code 2 env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" export --unknown

    local top_comp port_comp
    for shell_name in bash zsh powershell; do
        comp_out=$(NO_COLOR=1 "$RETA_BIN" completion "$shell_name")
        assert_contains "$comp_out" "reta __complete $shell_name"

        top_comp=$(NO_COLOR=1 "$RETA_BIN" __complete "$shell_name" 1 "")
        assert_contains "$top_comp" "port"
        assert_contains "$top_comp" "clean"
        assert_contains "$top_comp" "apply"

        port_comp=$(NO_COLOR=1 "$RETA_BIN" __complete "$shell_name" 2 port "")
        assert_contains "$port_comp" "list"
        assert_contains "$port_comp" "kill"
        assert_contains "$port_comp" "docker"
    done
}

run_test "wrapper parity smoke: port, clean, export, completions" test_wrapper_parity_smoke
run_test "reta init --update emits no WARN on fresh init"  test_init_update_clean_after_fresh_init
run_test "base.mk overrides emit no make warnings"         test_base_mk_overrides_suppress_make_warnings
run_test "check.sh fails when no checks can run"           test_check_sh_fails_when_no_tools_available
run_test "lazy template check warns on outdated .retasign" test_lazy_template_version_warning_on_reta_and_make
run_test "make NEXT macro prints steps and respects hints" test_next_macro_prints_steps_and_respects_hints
run_test "hidden commands are omitted from reta help"      test_hidden_commands_not_in_reta_help
run_test "lib/test.sh harness executes and reports"        test_shared_test_library_runs
run_test "lib/test.sh respects FORCE_COLOR and NO_COLOR"    test_shared_test_library_respects_force_and_no_color
run_test "all subcommands support --help"                test_all_subcommands_support_help
run_test "internal commands blocked for direct CLI"      test_internal_commands_blocked_for_direct_cli
run_test "reta c manages inline & live file prompts"     test_clip_set_show_list_rm
run_test "reta hook works without Makefile (staged)"     test_hook_works_without_makefile_and_blocks_staged_secret
run_test "hook and Makefile report missing reta"         test_hook_and_makefile_report_not_installed
run_test "reta hook works from git subdirectory"         test_hook_works_from_git_subdirectory
run_test "reta search filters dead dirs & jumps"         test_search_filters_dead_dirs_and_jumps
run_test "reta search adds missing signature on prompt"  test_search_prompts_to_add_missing_signature
run_test "reta search depth & name collision handling"   test_search_discovers_depth_and_handles_name_collision
run_test "reta init-env handles non-TTY empty keys"      test_init_env_non_tty_handles_empty_keys
run_test "reta doctor diagnoses missing ~/.reta"         test_doctor_runs_without_installed_home_reta
run_test "reta uninstall removes bin & completion links" test_uninstall_cleans_symlinks_and_completions