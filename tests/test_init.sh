#!/usr/bin/env bash
# Tests for `reta init`.

test_init_copies_templates() {
    mkdir -p fakehome
    HOME="$PWD/fakehome" "$RETA_BIN" init . >/dev/null
    for f in Makefile .env.example .retaexport .gitignore README.md .retasign AGENTS.md; do
        assert_file_exists "$f"
    done
    assert_file_not_exists .exportignore
    assert_contains "$(cat .retaexport)" "# ===RETA*==="
    assert_contains "$(cat .retaexport)" "# ==========="
    assert_contains "$(cat .retaexport)" "Blocks: ##NEW"
    assert_contains "$(cat .retaexport)" "##HIDDEN"

    local mk_content item
    mk_content=$(cat Makefile)
    for item in "# ===RETA*===" "# ===========" "TEST_CMD ?=" "check" "test"; do
        assert_contains "$mk_content" "$item"
    done

    local sig expected_ver
    sig=$(cat .retasign)
    expected_ver=$(cat "$RETA_ROOT/VERSION")
    python3 -c '
import re, sys
lines = sys.stdin.read().strip().splitlines()
assert len(lines) == 2, f"expected 2 lines in .retasign, got {lines!r}"
assert re.match(r"^RETA\*rid[0-9]+r$", lines[0]), f"unexpected signature: {lines[0]!r}"
assert lines[1] == f"template={sys.argv[1]}", f"unexpected template line: {lines[1]!r}"
' "$expected_ver" <<<"$sig"
}

test_init_update_refreshes_managed_block_and_retasign() {
    mkdir -p fakehome
    cat > Makefile <<'EOF'
# ===RETA*===
# legacy header
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)
# ===========

deploy:  ## Deploy service
	@echo "DEPLOYING"
EOF
    printf "RETA*rid123456789012r\ntemplate=0.1.0\n" > .retasign

    local dry_out
    dry_out=$(HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . --update --dry-run)
    assert_contains "$dry_out" "DO NOT EDIT THIS BLOCK"
    assert_file_not_exists Makefile.bak
    assert_contains "$(cat Makefile)" "# legacy header"

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . --update >/dev/null
    assert_file_exists Makefile.bak
    local updated expected_ver
    updated=$(cat Makefile)
    expected_ver=$(cat "$RETA_ROOT/VERSION")
    assert_not_contains "$updated" "# legacy header"
    assert_contains "$updated" "DO NOT EDIT THIS BLOCK"
    assert_contains "$updated" "deploy:  ## Deploy service"
    assert_contains "$(cat .retasign)" "RETA*rid123456789012r"
    assert_contains "$(cat .retasign)" "template=$expected_ver"

    cat > .retaexport <<'EOF'
# ===RETA*===
# outdated comment
# ===========

##NEW custom
##HIDDEN
tmp/
EOF
    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . --update >/dev/null
    local exp_cfg
    exp_cfg=$(cat .retaexport)
    assert_not_contains "$exp_cfg" "# outdated comment"
    assert_contains "$exp_cfg" "DO NOT EDIT THIS BLOCK"
    assert_contains "$exp_cfg" "##NEW custom"
    assert_contains "$exp_cfg" "##HIDDEN"
    assert_contains "$exp_cfg" "tmp/"
}

test_init_agents_file_variants() {
    mkdir -p fakehome proj_tpl proj_empty proj_off
    printf "Custom agent prompt\n" > prompt.md

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-file CLAUDE.md >/dev/null
    HOME="$PWD/fakehome" "$RETA_BIN" config agents-template prompt.md >/dev/null
    HOME="$PWD/fakehome" "$RETA_BIN" init proj_tpl >/dev/null
    assert_file_exists proj_tpl/CLAUDE.md
    assert_file_not_exists proj_tpl/AGENTS.md
    assert_eq "Custom agent prompt" "$(cat proj_tpl/CLAUDE.md)"

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-template "" >/dev/null
    HOME="$PWD/fakehome" "$RETA_BIN" init proj_empty >/dev/null
    assert_file_exists proj_empty/CLAUDE.md
    assert_eq "" "$(cat proj_empty/CLAUDE.md)"

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-file "" >/dev/null
    HOME="$PWD/fakehome" "$RETA_BIN" init proj_off >/dev/null
    assert_file_not_exists proj_off/CLAUDE.md
    assert_file_not_exists proj_off/AGENTS.md
}

test_init_does_not_overwrite() {
    mkdir -p fakehome
    echo "custom-content" > Makefile
    HOME="$PWD/fakehome" "$RETA_BIN" init . >/dev/null
    assert_eq "custom-content" "$(cat Makefile)" "Makefile must not be overwritten"
}

test_init_update_agents_file_with_confirmation() {
    mkdir -p fakehome proj
    printf "Prompt v1\n" > prompt.md

    HOME="$PWD/fakehome" "$RETA_BIN" config agents-template prompt.md >/dev/null
    HOME="$PWD/fakehome" "$RETA_BIN" init proj >/dev/null
    assert_eq "Prompt v1" "$(cat proj/AGENTS.md)"

    printf "Prompt v2\n" > prompt.md

    printf "n\n" | HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init proj --update >/dev/null
    assert_eq "Prompt v1" "$(cat proj/AGENTS.md)"

    printf "y\n" | HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init proj --update >/dev/null
    assert_eq "Prompt v2" "$(cat proj/AGENTS.md)"

    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init proj --update </dev/null >/dev/null
    assert_eq "Prompt v2" "$(cat proj/AGENTS.md)"
}

test_init_rejects_missing_target() {
    assert_exit_code 1 "$RETA_BIN" init /nonexistent/path
}

run_test "reta init copies all templates"               test_init_copies_templates
run_test "reta init --update refreshes managed block"   test_init_update_refreshes_managed_block_and_retasign
run_test "reta init --update prompts on agent change"   test_init_update_agents_file_with_confirmation
run_test "reta init handles agents config"              test_init_agents_file_variants
run_test "reta init does not overwrite"                 test_init_does_not_overwrite
run_test "reta init rejects missing target"             test_init_rejects_missing_target