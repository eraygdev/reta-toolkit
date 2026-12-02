package ui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"golang.org/x/term"
)

// Palette holds ANSI color codes.
type Palette struct {
	Bold    string
	Dim     string
	Cyan    string
	Green   string
	Yellow  string
	Magenta string
	Red     string
	Reset   string
}

func isTerminalWriter(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	if term.IsTerminal(int(file.Fd())) {
		return true
	}
	if file == os.Stdout || file == os.Stderr {
		return os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") != ""
	}
	return false
}

func paletteFor(w io.Writer) Palette {
	if !isTerminalWriter(w) {
		return Palette{}
	}
	return Palette{
		Bold:    "\033[1m",
		Dim:     "\033[2m",
		Cyan:    "\033[36m",
		Green:   "\033[32m",
		Yellow:  "\033[1;33m",
		Magenta: "\033[1;35m",
		Red:     "\033[31m",
		Reset:   "\033[0m",
	}
}

// Colors returns stdout ANSI palette.
func Colors() Palette {
	return paletteFor(os.Stdout)
}

func readConfigValue(key string) string {
	cfgPath, err := paths.ConfigFile()
	if err != nil || cfgPath == "" {
		return ""
	}
	values, err := fsutil.ParseKeyValueFile(cfgPath)
	if err != nil {
		return ""
	}
	return values[key]
}

// HintsEnabled checks Next steps setting.
func HintsEnabled() bool {
	switch strings.ToLower(os.Getenv("RETA_HINTS")) {
	case "off", "false", "0", "no":
		return false
	case "on", "true", "1", "yes":
		return true
	}
	return readConfigValue("hints") != "off"
}

// LearnEnabled checks learning mode setting.
func LearnEnabled() bool {
	switch strings.ToLower(os.Getenv("RETA_LEARN")) {
	case "off", "false", "0", "no":
		return false
	case "on", "true", "1", "yes":
		return true
	}
	return readConfigValue("learn") == "on"
}

// PrintDim writes an indented dimmed message using the color capability of w.
func PrintDim(w io.Writer, text string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "  %s%s%s\n", c.Dim, text, c.Reset)
}

// PrintDim prints dimmed line.
func StatusOK(w io.Writer, msg string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Green, "OK", c.Reset, msg)
}

// StatusWarn prints WARN status.
func StatusWarn(w io.Writer, msg string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Yellow, "WARN", c.Reset, msg)
}

// StatusFail prints FAIL status.
func StatusFail(w io.Writer, msg string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Red, "FAIL", c.Reset, msg)
}

// StatusErr prints ERR status.
func StatusErr(w io.Writer, msg string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Red, "ERR", c.Reset, msg)
}

// StatusSkip prints skip status.
func StatusSkip(w io.Writer, msg string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Dim, "skip", c.Reset, msg)
}

// PrintError prints formatted error.
func PrintError(w io.Writer, msg string) {
	c := paletteFor(w)
	fmt.Fprintf(w, "%sError:%s %s\n", c.Red, c.Reset, msg)
}

// NextSteps prints follow-up hints.
func NextSteps(steps []string) {
	if len(steps) == 0 || !HintsEnabled() {
		return
	}
	c := Colors()
	fmt.Printf("\n%sNext steps:%s\n", c.Bold, c.Reset)
	for _, step := range steps {
		fmt.Printf("  → %s\n", step)
	}
}

// ReadLine reads single stdin line.
func ReadLine() (string, error) {
	var buf [1]byte
	var line []byte
	for {
		n, err := os.Stdin.Read(buf[:])
		if n > 0 {
			if buf[0] == '\n' {
				return strings.TrimSuffix(string(line), "\r"), nil
			}
			line = append(line, buf[0])
		}
		if err != nil {
			if len(line) > 0 {
				return strings.TrimSuffix(string(line), "\r"), nil
			}
			return "", err
		}
	}
}

// ConfirmYes prompts yes/no confirmation.
func ConfirmYes(w io.Writer, prompt string) bool {
	if prompt != "" {
		fmt.Fprint(w, prompt)
	}
	line, err := ReadLine()
	if err != nil && line == "" {
		return false
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes"
}
