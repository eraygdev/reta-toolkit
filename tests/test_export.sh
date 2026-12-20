#!/usr/bin/env bash

test_export_requires_retasign() {
    mkdir -p proj
    echo "print('hello')" > proj/app.py

    run_capture env RETA_INTERNAL=1 NO_COLOR=1 "$RETA_BIN" export -r proj
    assert_eq "1" "$CAPTURED_RC" "export must require .retasign"
    assert_contains "$CAPTURED_OUT" "reta init"
}

test_export_defaults_to_exports_dir() {
    mkdir -p proj
    write_retasign proj
    echo "print('hello')" > proj/app.py

    RETA_INTERNAL=1 "$RETA_BIN" export -r proj >/dev/null
    assert_file_exists proj/exports/project_export.md
    assert_file_not_exists proj/project_export.md
}

test_export_dir_dot_writes_to_root() {
    mkdir -p proj
    write_retasign proj
    echo "print('hello')" > proj/app.py

    RETA_INTERNAL=1 "$RETA_BIN" export -r proj --dir . >/dev/null
    assert_file_exists proj/project_export.md
    assert_file_not_exists proj/exports/project_export.md
}

test_clean_regenerates_export_in_custom_dir() {
    mkdir -p proj/custom_out
    write_retasign proj
    echo "OLD_CONTENT" > proj/custom_out/project_export.md
    echo "print('new')" > proj/app.py

    RETA_INTERNAL=1 "$RETA_BIN" export -r proj --dir custom_out --clean >/dev/null
    assert_file_exists proj/custom_out/project_export.md
    local content
    content=$(cat proj/custom_out/project_export.md)
    assert_not_contains "$content" "OLD_CONTENT"
    assert_contains "$content" "print('new')"
}

test_clean_exports_refuses_non_exports_dir() {
    mkdir -p proj/custom_out
    write_retasign proj
    echo "keep" > proj/custom_out/project_export.md
    echo "print('hi')" > proj/app.py

    assert_exit_code 1 env RETA_INTERNAL=1 "$RETA_BIN" export -r proj --dir custom_out --clean-exports
    assert_file_exists proj/custom_out/project_export.md
}

test_clean_exports_refuses_when_project_root_named_exports() {
    mkdir -p exports/exports
    write_retasign exports
    echo "keep" > exports/exports/project_export.md
    echo "print('hi')" > exports/app.py

    assert_exit_code 1 env RETA_INTERNAL=1 "$RETA_BIN" export -r exports --dir exports --clean-exports
    assert_file_exists exports/exports/project_export.md
}

test_clean_exports_clears_files_and_keeps_dir() {
    mkdir -p proj/exports/sub
    write_retasign proj
    echo "a" > proj/exports/project_export.md
    echo "b" > proj/exports/sub/extra.txt
    echo "print('hi')" > proj/app.py

    local out
    out=$(printf "y\n" | RETA_INTERNAL=1 "$RETA_BIN" export -r proj --clean-exports 2>&1)
    assert_contains "$out" "2 file(s)"
    assert_file_not_exists proj/exports/project_export.md
    assert_file_not_exists proj/exports/sub/extra.txt
    if [ ! -d proj/exports ]; then
        echo "expected proj/exports directory to remain"
        return 1
    fi
}

test_make_help_displays_dynamic_dir() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home

    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)

DIR := custom_exports
EOF

    local out_proj out_cli
    out_proj=$(HOME="$PWD/fakehome" make --no-print-directory help)
    assert_contains "$out_proj" "Export source for AI context (DIR=custom_exports)"

    out_cli=$(HOME="$PWD/fakehome" make --no-print-directory help DIR=.)
    assert_contains "$out_cli" "Export source for AI context (DIR=.)"
}

test_make_export_src_writes_to_project_exports_dir() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home
    mkdir -p src other
    write_retasign
    echo "print('src')" > src/main.py
    echo "print('other')" > other/ignored.py
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)
EOF

    HOME="$PWD/fakehome" make --no-print-directory export SRC=./src >/dev/null
    assert_file_exists exports/project_export.md
    assert_file_not_exists src/exports/project_export.md

    local content
    content=$(cat exports/project_export.md)
    assert_contains "$content" "main.py"
    assert_not_contains "$content" "ignored.py"
}

setup_fake_clipboard() {
    mkdir -p fakebin
    cat > fakebin/xclip <<'EOF'
#!/usr/bin/env bash
cat > "$CLIP_CAPTURE"
EOF
    cp fakebin/xclip fakebin/wl-copy
    cat > fakebin/osascript <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "-e" ]; then
    shift 2
fi
for p in "$@"; do
    printf 'file://%s\n' "$p"
done > "$CLIP_CAPTURE"
EOF
    chmod +x fakebin/xclip fakebin/wl-copy fakebin/osascript
}

test_make_export_c_generates_and_invokes_clip() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home
    setup_fake_clipboard
    write_retasign
    echo "print('hello')" > app.py
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)
EOF

    local clip_out
    clip_out="$PWD/clip_uri.txt"
    DISPLAY=":0" CLIP_CAPTURE="$clip_out" PATH="$PWD/fakebin:$PATH" HOME="$PWD/fakehome" \
        make --no-print-directory export-c >/dev/null
    assert_file_exists exports/project_export.md
    assert_contains "$(cat "$clip_out")" "file://"
    assert_contains "$(cat "$clip_out")" "project_export.md"
}

test_make_export_code_excludes_tests_and_readme() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home
    mkdir -p tests lib templates
    write_retasign
    echo "package main" > main.go
    echo "package main" > main_test.go
    echo "echo helper" > lib/test.sh
    echo "echo test" > tests/run.sh
    echo "# Docs" > README.md
    echo "# Template Docs" > templates/README.md
    echo "# DETAILED" > templates/.exportignore
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)
EOF

    HOME="$PWD/fakehome" make --no-print-directory export-code >/dev/null
    assert_file_exists exports/project_export.md
    local content
    content=$(cat exports/project_export.md)
    assert_contains "$content" "main.go"
    assert_contains "$content" "lib/test.sh"
    assert_contains "$content" "templates/README.md"
    assert_contains "$content" "templates/.exportignore"
    assert_not_contains "$content" "main_test.go"
    assert_not_contains "$content" "tests/run.sh"
    assert_not_contains "$content" "- \`README.md\`"
    assert_not_contains "$content" "## \`README.md\`"
}

test_make_export_code_c_exports_and_copies() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home
    setup_fake_clipboard
    write_retasign
    echo "print('app')" > app.py
    echo "print('test')" > test_app.py
    echo "# Readme" > README.md
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)
EOF

    local clip_out="$PWD/clip_code_uri.txt"
    DISPLAY=":0" CLIP_CAPTURE="$clip_out" PATH="$PWD/fakebin:$PATH" HOME="$PWD/fakehome" \
        make --no-print-directory export-code-c >/dev/null
    assert_file_exists exports/project_export.md
    local content
    content=$(cat exports/project_export.md)
    assert_contains "$content" "app.py"
    assert_not_contains "$content" "test_app.py"
    assert_not_contains "$content" "README.md"
    assert_contains "$(cat "$clip_out")" "project_export.md"
}

run_test "export requires .retasign"                         test_export_requires_retasign
run_test "export defaults to exports/ dir"                   test_export_defaults_to_exports_dir
run_test "export --dir . writes to project root"             test_export_dir_dot_writes_to_root
run_test "export --clean regenerates in custom dir"          test_clean_regenerates_export_in_custom_dir
run_test "clean-exports refuses non-exports dir"             test_clean_exports_refuses_non_exports_dir
run_test "clean-exports refuses project root named exports"  test_clean_exports_refuses_when_project_root_named_exports
run_test "clean-exports removes contents and keeps folder"   test_clean_exports_clears_files_and_keeps_dir
run_test "make help reflects DIR dynamically"                test_make_help_displays_dynamic_dir
run_test "make export SRC=./src writes to project exports"   test_make_export_src_writes_to_project_exports_dir
run_test "make export-c exports and copies file URI"         test_make_export_c_generates_and_invokes_clip
run_test "make export-code excludes tests and README"        test_make_export_code_excludes_tests_and_readme
test_make_export_new_and_newtree_blocks() {
    command -v make >/dev/null 2>&1 || return 0
    setup_fake_home
    mkdir -p src assets docs
    write_retasign
    echo "package main" > src/main.go
    printf "png" > assets/logo.png
    echo "# Secret" > docs/secret.md
    cat > .retaexport <<'EOF'
##NEWTREE assets
assets/

##NEW app
##TREE assets
##HIDDEN
docs/
EOF
    cat > Makefile <<'EOF'
RETA_BASE := $(HOME)/.reta/lib/base.mk
include $(RETA_BASE)
EOF

    HOME="$PWD/fakehome" make --no-print-directory export-app >/dev/null
    assert_file_exists exports/export_app.md
    local app_out
    app_out=$(cat exports/export_app.md)
    assert_contains "$app_out" "src/main.go"
    assert_contains "$app_out" "## Tree: \`assets\`"
    assert_not_contains "$app_out" "secret.md"

    HOME="$PWD/fakehome" make --no-print-directory export-assets >/dev/null
    assert_file_exists exports/tree_assets.md
    assert_contains "$(cat exports/tree_assets.md)" "[1 .png · 3 bytes]"
}

run_test "make export-code-c exports and copies file URI"    test_make_export_code_c_exports_and_copies
run_test "make export-<new> and <newtree> output names"     test_make_export_new_and_newtree_blocks