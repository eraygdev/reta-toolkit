//go:build darwin

package clip

import (
	"fmt"
	"os/exec"
	"strings"
)

// ClipboardTool detects macOS clipboard tool.
func ClipboardTool() (string, bool) {
	if _, err := exec.LookPath("pbcopy"); err == nil {
		return "pbcopy", true
	}
	return "", false
}

func writeSystemClipboard(text string) error {
	if _, err := exec.LookPath("pbcopy"); err != nil {
		return fmt.Errorf("pbcopy is not available on PATH")
	}
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running pbcopy: %w", err)
	}
	return nil
}

func writeSystemClipboardFiles(absPaths []string) error {
	if len(absPaths) == 0 {
		return fmt.Errorf("no files provided for clipboard")
	}
	if _, err := exec.LookPath("osascript"); err != nil {
		return fmt.Errorf("osascript is not available on PATH")
	}
	script := `on run argv
	set fileList to {}
	repeat with p in argv
		set end of fileList to ((POSIX file (contents of p)) as alias)
	end repeat
	set the clipboard to fileList
end run`
	args := make([]string, 0, 2+len(absPaths))
	args = append(args, "-e", script)
	args = append(args, absPaths...)
	cmd := exec.Command("osascript", args...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running osascript: %w", err)
	}
	return nil
}
