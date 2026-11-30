package hint

import (
	"bufio"
	"os"
	"regexp"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/ui"
)

var nextCommentRE = regexp.MustCompile(`(?i)^\s*#\s*next(?:\s+\d+)?:\s*(.+)$`)
var targetHeaderRE = regexp.MustCompile(`^([a-zA-Z0-9_.-]+)\s*:`)

// PrintTargetNextSteps scans makefile for target and prints associated Next steps.
func PrintTargetNextSteps(makefile, target string) error {
	if !ui.HintsEnabled() {
		return nil
	}

	f, err := os.Open(makefile)
	if err != nil {
		return nil
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	var pending []string
	var matchedSteps []string

	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		if m := nextCommentRE.FindStringSubmatch(line); len(m) == 2 {
			pending = append(pending, strings.TrimSpace(m[1]))
			continue
		}

		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			continue
		}

		if m := targetHeaderRE.FindStringSubmatch(line); len(m) == 2 {
			tName := m[1]
			if tName == target && len(pending) > 0 {
				matchedSteps = append([]string{}, pending...)
				break
			}
			pending = nil
			continue
		}

		pending = nil
	}

	if len(matchedSteps) > 0 {
		ui.NextSteps(matchedSteps)
	}
	return nil
}

// Run executes the hint command from CLI arguments.
func Run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return nil
	}
	target := args[0]
	mkPath := "Makefile"
	if len(args) > 1 {
		mkPath = args[1]
	}
	return PrintTargetNextSteps(mkPath, target)
}
