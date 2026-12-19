#!/usr/bin/env bash
set -euo pipefail

RETA_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
TARGET="$HOME/.local/bin"

if [ -z "${NO_COLOR:-}" ] && { [ -t 1 ] || [ -n "${FORCE_COLOR:-}" ] || [ -n "${CLICOLOR_FORCE:-}" ]; }; then
    C_BOLD=$'\033[1m'
    C_DIM=$'\033[2m'
    C_GREEN=$'\033[32m'
    C_YELLOW=$'\033[1;33m'
    C_CYAN=$'\033[36m'
    C_RED=$'\033[31m'
    C_RESET=$'\033[0m'
else
    C_BOLD=""
    C_DIM=""
    C_GREEN=""
    C_YELLOW=""
    C_CYAN=""
    C_RED=""
    C_RESET=""
fi

status_ok()   { printf "  %s%-5s%s %s\n" "$C_GREEN" "OK" "$C_RESET" "$1"; }
status_warn() { printf "  %s%-5s%s %s\n" "$C_YELLOW" "WARN" "$C_RESET" "$1"; }
status_err()  { printf "  %s%-5s%s %s\n" "$C_RED" "ERR" "$C_RESET" "$1" >&2; }

printf "%sreta installer (Go)%s\n" "$C_BOLD" "$C_RESET"
printf "%sSource:%s %s\n\n" "$C_DIM" "$C_RESET" "$RETA_DIR"

if ! command -v go >/dev/null 2>&1; then
    status_err "'go' is required to build from source."
    echo "Or install prebuilt binary via: curl -fsSL https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.sh | sh" >&2
    exit 1
fi

mkdir -p "$TARGET"

if [ "$RETA_DIR" = "$HOME/.reta" ]; then
    status_ok "already at ~/.reta"
else
    if [ -L "$HOME/.reta" ]; then
        rm -f "$HOME/.reta"
    elif [ -e "$HOME/.reta" ]; then
        status_err "~/.reta exists but is not a symlink."
        echo "Move or remove ~/.reta (e.g. 'mv ~/.reta ~/.reta.bak') and re-run ./install.sh." >&2
        exit 1
    fi
    ln -sfn "$RETA_DIR" "$HOME/.reta"
    status_ok "~/.reta -> $RETA_DIR"
fi

if [ -f "$RETA_DIR/go.mod" ]; then
    while IFS= read -r rep_target; do
        [ -n "$rep_target" ] || continue
        case "$rep_target" in
            /*) abs_target="$rep_target" ;;
            *) abs_target="$RETA_DIR/$rep_target" ;;
        esac
        if [ ! -f "$abs_target/go.mod" ]; then
            status_err "missing local go.mod replace target: $rep_target"
            echo "Clone sibling repositories beside $RETA_DIR or install prebuilt binaries via scripts/install.sh." >&2
            exit 1
        fi
    done < <(awk '
        function trim(s) { gsub(/^[ \t]+|[ \t]+$/, "", s); return s }
        {
            sub(/[ \t]*\/\/.*$/, "")
            line = trim($0)
            if (line == "") next
            if (in_block) {
                if (line == ")") { in_block = 0; next }
            } else if (line ~ /^replace[ \t]*\($/) {
                in_block = 1; next
            } else if (line ~ /^replace[ \t]+/) {
                sub(/^replace[ \t]+/, "", line)
            } else {
                next
            }
            idx = index(line, "=>")
            if (idx > 0) {
                rhs = trim(substr(line, idx + 2))
                gsub(/^["`]|["`]$/, "", rhs)
                if (rhs ~ /^(\.\.?\/|\/)/) print rhs
            }
        }
    ' "$RETA_DIR/go.mod")
fi

printf "%sBuilding Go binary...%s\n" "$C_CYAN" "$C_RESET"
rm -f "$TARGET/reta"
(cd "$RETA_DIR" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$TARGET/reta" ./cmd/reta)
chmod +x "$TARGET/reta"
status_ok "installed $TARGET/reta"

if ! "$TARGET/reta" port --help >/dev/null 2>&1 \
    || ! "$TARGET/reta" clean --help >/dev/null 2>&1 \
    || ! RETA_INTERNAL=1 "$TARGET/reta" export --help >/dev/null 2>&1; then
    status_err "built binary failed integration checks (port, clean, export)"
    exit 1
fi
status_ok "verified reta-system (port, clean) and reta-export (export)"

case ":$PATH:" in
    *":$TARGET:"*)
        status_ok "$TARGET is on PATH"
        ;;
    *)
        echo ""
        status_warn "$TARGET is not on PATH. Add to ~/.zshrc or ~/.bashrc:"
        echo "        export PATH=\"\$HOME/.local/bin:\$PATH\""
        ;;
esac

echo ""
printf "%sShell completion:%s\n" "$C_BOLD" "$C_RESET"
BASH_COMPLETION_DIR="$HOME/.local/share/bash-completion/completions"
mkdir -p "$BASH_COMPLETION_DIR"
rm -f "$BASH_COMPLETION_DIR/reta"
"$TARGET/reta" completion bash > "$BASH_COMPLETION_DIR/reta"
status_ok "bash: $BASH_COMPLETION_DIR/reta"

if command -v zsh >/dev/null 2>&1; then
    ZSH_COMPLETION_DIR="$HOME/.zfunc"
    mkdir -p "$ZSH_COMPLETION_DIR"
    rm -f "$ZSH_COMPLETION_DIR/_reta"
    "$TARGET/reta" completion zsh > "$ZSH_COMPLETION_DIR/_reta"
    status_ok "zsh:  $ZSH_COMPLETION_DIR/_reta"
    if ! grep -qs "fpath.*\.zfunc" "$HOME/.zshrc" 2>/dev/null; then
        status_warn "zsh: add 'fpath+=~/.zfunc' and 'autoload -Uz compinit && compinit' to ~/.zshrc"
    fi
fi

RCD_START="# ===RETA*==="
RCD_END="# ==========="
RCD_BLOCK='# ===RETA*===
command -v reta >/dev/null 2>&1 && eval "$(reta shell-init)"
# ==========='

for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
    [ -f "$rc" ] || continue
    if grep -Fqsx "$RCD_START" "$rc" 2>/dev/null; then
        if ! awk -v start="$RCD_START" -v end="$RCD_END" '
            $0 == start { in_block = 1; next }
            in_block && $0 == end { closed = 1; exit 0 }
            END { exit(closed ? 0 : 1) }
        ' "$rc"; then
            status_warn "found '$RCD_START' without closing '$RCD_END' in $rc; skipped"
            continue
        fi
        tmp_rc="$(mktemp)"
        awk -v start="$RCD_START" -v end="$RCD_END" -v block="$RCD_BLOCK" '
            $0 == start { print block; skip = 1; next }
            skip && $0 == end { skip = 0; next }
            !skip { print }
        ' "$rc" > "$tmp_rc"
        if ! cmp -s "$tmp_rc" "$rc"; then
            cat "$tmp_rc" > "$rc"
            status_ok "updated rcd block in $rc"
        else
            status_ok "rcd block up to date in $rc"
        fi
        rm -f "$tmp_rc"
    else
        printf '\n%s\n' "$RCD_BLOCK" >> "$rc"
        status_ok "added rcd block to $rc"
    fi
done

echo ""
status_ok "reta installed"
"$TARGET/reta" doctor || true