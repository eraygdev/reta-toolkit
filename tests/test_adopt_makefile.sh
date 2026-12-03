#!/usr/bin/env bash

test_adopt_unit_suite() {
    (cd "$RETA_ROOT" && go test ./internal/adopt)
}

test_adopt_dry_run_does_not_modify() {
    cat > Makefile <<'EOF'
build:
	echo building
EOF
    local out
    out=$(NO_COLOR=1 "$RETA_BIN" adopt-makefile Makefile --dry-run)
    assert_contains "$out" "include \$(RETA_BASE)"
    assert_file_not_exists Makefile.bak
    assert_not_contains "$(cat Makefile)" "RETA_BASE"
}

test_adopt_creates_backup_and_converts() {
    cat > Makefile <<'EOF'
help:
	@echo "  make run   Start service"

run:
	echo running
EOF
    NO_COLOR=1 "$RETA_BIN" adopt-makefile Makefile >/dev/null
    assert_file_exists Makefile.bak
    assert_file_exists .retasign

    local orig conv
    orig=$(cat Makefile.bak)
    conv=$(cat Makefile)
    assert_not_contains "$orig" "RETA_BASE"
    assert_contains "$conv" "include \$(RETA_BASE)"
    assert_contains "$conv" "run:  ## Start service"
    assert_contains "$conv" "# help:"
}

test_adopt_no_backup_flag() {
    cat > Makefile <<'EOF'
build:
	echo ok
EOF
    NO_COLOR=1 "$RETA_BIN" adopt-makefile Makefile --no-backup >/dev/null
    assert_file_not_exists Makefile.bak
    assert_contains "$(cat Makefile)" "build:  ## EDIT_HERE: add description"
}

test_adopt_skips_already_converted() {
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)

build:  ## Build
	echo ok
EOF
    local out
    out=$(NO_COLOR=1 "$RETA_BIN" adopt-makefile Makefile)
    assert_contains "$out" "skip"
    assert_file_not_exists Makefile.bak
}

test_adopt_missing_file_exits_1() {
    assert_exit_code 1 "$RETA_BIN" adopt-makefile nonexistent.mk
}

test_init_convert_flag_adopts_and_copies_other_templates() {
    mkdir -p fakehome
    cat > Makefile <<'EOF'
# --- BUILD ---
compile: # Compile app
	echo compiling
EOF
    HOME="$PWD/fakehome" NO_COLOR=1 "$RETA_BIN" init . --convert >/dev/null
    for f in Makefile.bak .env.example .gitignore README.md; do
        assert_file_exists "$f"
    done

    local conv
    conv=$(cat Makefile)
    assert_contains "$conv" "# === BUILD ==="
    assert_contains "$conv" "compile:  ## Compile app"
}

test_converted_makefile_runs_with_make() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home

    cat > Makefile <<'EOF'
help:
	@echo "  make status   Check status"

status:
	@echo "STATUS_OK"

# --- DATA ---
migrate:
	@echo "MIGRATED"
EOF
    NO_COLOR=1 "$RETA_BIN" adopt-makefile Makefile --no-backup >/dev/null

    local help_out run_out item
    help_out=$(HOME="$PWD/fakehome" make --no-print-directory help)
    for item in "Project-specific targets" "status" "Check status" "DATA" "migrate" "EDIT_HERE: add description"; do
        assert_contains "$help_out" "$item"
    done

    python3 -c '
import sys
lines = sys.stdin.read().splitlines()
idx = next(i for i, l in enumerate(lines) if "Project-specific targets" in l)
assert lines[idx + 1].strip() == "", f"expected blank line after header, got {lines[idx + 1]!r}"
assert "hi" in lines[idx + 2], f"expected hi target first, got {lines[idx + 2]!r}"
assert "status" in lines[idx + 3], f"expected status target second, got {lines[idx + 3]!r}"
' <<<"$help_out"

    assert_contains "$(cat Makefile)" "hi:  ## Say hello"
    assert_eq "Hi👋" "$(HOME="$PWD/fakehome" make --no-print-directory hi)"

    run_out=$(HOME="$PWD/fakehome" make --no-print-directory status)
    assert_eq "STATUS_OK" "$run_out"
}

test_adopt_skips_greeting_hi_when_target_exists() {
    cat > Makefile <<'EOF'
hi:  ## Custom greeting
	@echo "CUSTOM_HI"
EOF
    NO_COLOR=1 "$RETA_BIN" adopt-makefile Makefile --no-backup >/dev/null
    local conv
    conv=$(cat Makefile)
    assert_contains "$conv" "Custom greeting"
    assert_not_contains "$conv" "Say hello"
}

run_test "adopt-makefile unit test suite"           test_adopt_unit_suite
run_test "adopt-makefile --dry-run keeps original"  test_adopt_dry_run_does_not_modify
run_test "adopt-makefile creates backup & converts" test_adopt_creates_backup_and_converts
run_test "adopt-makefile --no-backup skips backup"  test_adopt_no_backup_flag
run_test "adopt-makefile skips already converted"   test_adopt_skips_already_converted
run_test "adopt-makefile exits 1 on missing file"   test_adopt_missing_file_exits_1
run_test "adopt-makefile keeps existing hi target"  test_adopt_skips_greeting_hi_when_target_exists
run_test "reta init --convert adopts Makefile"      test_init_convert_flag_adopts_and_copies_other_templates
run_test "converted Makefile works with GNU make"   test_converted_makefile_runs_with_make