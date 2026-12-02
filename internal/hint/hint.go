package hint

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

var nextCommentRE = regexp.MustCompile(`(?i)^\s*#\s*next(?:\s+\d+)?:\s*(.+)$`)
var targetHeaderRE = regexp.MustCompile(`^([a-zA-Z0-9_.-]+)\s*:`)

func findTargetNextSteps(makefile, target string) ([]string, error) {
	f, err := os.Open(makefile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("opening %s: %w", makefile, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	var pending []string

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
			if m[1] == target && len(pending) > 0 {
				return append([]string{}, pending...), nil
			}
			pending = nil
			continue
		}

		pending = nil
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", makefile, err)
	}
	return nil, nil
}

// PrintTargetNextSteps prints target Next steps.
func PrintTargetNextSteps(makefile, target string) error {
	if !ui.HintsEnabled() {
		return nil
	}

	matchedSteps, err := findTargetNextSteps(makefile, target)
	if err != nil {
		return err
	}
	if len(matchedSteps) > 0 {
		ui.NextSteps(matchedSteps)
	}
	return nil
}

// Run prints Makefile target hints.
func Run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return nil
	}
	if !ui.HintsEnabled() {
		return nil
	}

	target := args[0]
	if len(args) > 1 {
		return PrintTargetNextSteps(args[1], target)
	}

	steps, err := findTargetNextSteps("Makefile", target)
	if err != nil {
		return err
	}
	if len(steps) > 0 {
		ui.NextSteps(steps)
		return nil
	}
	retaRoot, err := paths.RetaRoot()
	if err != nil {
		return err
	}
	baseMK := filepath.Join(retaRoot, "lib", "base.mk")
	steps, err = findTargetNextSteps(baseMK, target)
	if err != nil {
		return err
	}
	if len(steps) > 0 {
		ui.NextSteps(steps)
	}
	return nil
}
