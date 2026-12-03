//go:build linux

package clip

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

type clipboardCandidate struct {
	bin  string
	args []string
}

func lookupClipboardCommand(wayland, x11, fallback []clipboardCandidate) (string, []string, bool) {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		for _, cand := range wayland {
			if _, err := exec.LookPath(cand.bin); err == nil {
				return cand.bin, cand.args, true
			}
		}
	}
	if os.Getenv("DISPLAY") != "" {
		for _, cand := range x11 {
			if _, err := exec.LookPath(cand.bin); err == nil {
				return cand.bin, cand.args, true
			}
		}
	}
	for _, cand := range fallback {
		if _, err := exec.LookPath(cand.bin); err == nil {
			return cand.bin, cand.args, true
		}
	}
	return "", nil, false
}

func detectClipboardCommand() (bin string, args []string, ok bool) {
	return lookupClipboardCommand(
		[]clipboardCandidate{{bin: "wl-copy"}},
		[]clipboardCandidate{
			{bin: "xclip", args: []string{"-selection", "clipboard"}},
			{bin: "xsel", args: []string{"--clipboard", "--input"}},
		},
		[]clipboardCandidate{
			{bin: "xclip", args: []string{"-selection", "clipboard"}},
			{bin: "xsel", args: []string{"--clipboard", "--input"}},
			{bin: "wl-copy"},
			{bin: "clip.exe"},
		},
	)
}

// ClipboardTool detects Linux clipboard tool.
func ClipboardTool() (string, bool) {
	bin, _, ok := detectClipboardCommand()
	return bin, ok
}

func detectClipboardPasteCommand() (bin string, args []string, ok bool) {
	return lookupClipboardCommand(
		[]clipboardCandidate{{bin: "wl-paste", args: []string{"--no-newline"}}},
		[]clipboardCandidate{
			{bin: "xclip", args: []string{"-selection", "clipboard", "-o"}},
			{bin: "xsel", args: []string{"--clipboard", "--output"}},
		},
		[]clipboardCandidate{
			{bin: "wl-paste", args: []string{"--no-newline"}},
			{bin: "xclip", args: []string{"-selection", "clipboard", "-o"}},
			{bin: "xsel", args: []string{"--clipboard", "--output"}},
		},
	)
}

func readSystemClipboard() (string, error) {
	bin, args, ok := detectClipboardPasteCommand()
	if !ok {
		return "", fmt.Errorf("no clipboard paste tool found on PATH (install wl-clipboard or xclip)")
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		return "", fmt.Errorf("running %s: %w", bin, err)
	}
	return string(out), nil
}

func writeSystemClipboard(text string) error {
	bin, args, ok := detectClipboardCommand()
	if !ok {
		return fmt.Errorf("no clipboard tool found on PATH (install wl-clipboard or xclip)")
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = strings.NewReader(text)
	// Avoid Wait() hang on clipboard.
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running %s: %w", bin, err)
	}
	return nil
}

func formatFileURIList(absPaths []string) string {
	var b strings.Builder
	for _, p := range absPaths {
		u := url.URL{Scheme: "file", Path: p}
		b.WriteString(u.String())
		b.WriteString("\r\n")
	}
	return b.String()
}

func detectFileClipboardCommand() (bin string, args []string, err error) {
	wl := clipboardCandidate{bin: "wl-copy", args: []string{"--type", "text/uri-list"}}
	xc := clipboardCandidate{bin: "xclip", args: []string{"-selection", "clipboard", "-t", "text/uri-list"}}
	if b, a, ok := lookupClipboardCommand(
		[]clipboardCandidate{wl},
		[]clipboardCandidate{xc},
		[]clipboardCandidate{xc, wl},
	); ok {
		return b, a, nil
	}
	return "", nil, fmt.Errorf("copying files to clipboard requires xclip or wl-clipboard on PATH")
}

func writeSystemClipboardFiles(absPaths []string) error {
	if len(absPaths) == 0 {
		return fmt.Errorf("no files provided for clipboard")
	}
	bin, args, err := detectFileClipboardCommand()
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = strings.NewReader(formatFileURIList(absPaths))
	// Avoid Wait() hang on clipboard.
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running %s: %w", bin, err)
	}
	return nil
}
