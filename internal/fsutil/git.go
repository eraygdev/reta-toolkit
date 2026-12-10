package fsutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// IsGitRepo reports git repository status.
func IsGitRepo(root string) bool {
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return true
	}
	cmd := exec.Command("git", "-C", root, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// GitToplevel resolves repository root path.
func GitToplevel(root string) (string, bool) {
	cmd := exec.Command("git", "-C", root, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return "", false
	}
	if abs, absErr := filepath.Abs(trimmed); absErr == nil {
		return abs, true
	}
	return trimmed, true
}

// GitCommonDir resolves git common directory.
func GitCommonDir(root string) (string, bool) {
	cmd := exec.Command("git", "-C", root, "rev-parse", "--git-common-dir")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	raw := strings.TrimSpace(string(out))
	if raw == "" {
		return "", false
	}
	if !filepath.IsAbs(raw) {
		return filepath.Clean(filepath.Join(root, raw)), true
	}
	return filepath.Clean(raw), true
}
