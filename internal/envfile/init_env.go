package envfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

func printInitEnvHelp() {
	fmt.Println("Usage: reta init-env [-i INPUT] [-o OUTPUT] [-f] [-n]")
	fmt.Println("")
	fmt.Println("Generate .env from .env.example. Resolves special markers.")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  -i, --input FILE   Template file (default: .env.example)")
	fmt.Println("  -o, --output FILE  Output file (default: .env)")
	fmt.Println("  -f, --force        Overwrite output if it exists")
	fmt.Println("  -n, --dry-run      Show result without writing")
	fmt.Println("  -h, --help         Show this help message")
}

// RunInitEnv generates .env file.
func RunInitEnv(args []string) error {
	parser := cli.NewParser()
	inputPath := ".env.example"
	outputPath := ".env"
	var shouldForce bool
	var isDryRun bool
	var showHelp bool

	parser.Bool(&showHelp, "help", "h")
	parser.Bool(&shouldForce, "force", "f")
	parser.Bool(&isDryRun, "dry-run", "n")
	parser.String(&inputPath, "input", "i")
	parser.String(&outputPath, "output", "o")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printInitEnvHelp()
		return nil
	}
	if len(pos) > 0 {
		return cli.Exit(2, "unexpected argument: %s", pos[0])
	}
	if err := retasign.RequireSignatureForPath(filepath.Dir(inputPath)); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	c := ui.Colors()
	if _, err := os.Stat(inputPath); err != nil {
		cwd, _ := os.Getwd()
		return cli.Exit(1, "%s not found in %s", inputPath, cwd)
	}

	if _, err := os.Stat(outputPath); err == nil && !shouldForce {
		return cli.Exit(1, "%s already exists. Use %s--force%s to overwrite.", outputPath, c.Bold, c.Reset)
	}

	rawBytes, err := os.ReadFile(inputPath)
	if err != nil {
		return cli.Wrap(1, err, "reading %s", inputPath)
	}

	fmt.Printf("%sreta init-env%s\n", c.Bold, c.Reset)
	fmt.Printf("  source: %s\n", inputPath)
	fmt.Printf("  output: %s\n", outputPath)
	fmt.Println()

	text := strings.TrimSuffix(fsutil.NormalizeText(string(rawBytes)), "\n")
	rawLines := strings.Split(text, "\n")
	outputLines := make([]string, 0, len(rawLines))
	secretCount, hashCount, promptCount, skipCount := 0, 0, 0, 0
	isTTY := isStdinTTY()

	for _, rawLine := range rawLines {
		stripped := strings.TrimSpace(rawLine)
		if stripped == "" || strings.HasPrefix(stripped, "#") || !strings.Contains(rawLine, "=") {
			outputLines = append(outputLines, rawLine)
			continue
		}

		linePrefix := ""
		lineBody := rawLine
		if strings.HasPrefix(stripped, exportPrefix) {
			idx := strings.Index(rawLine, exportPrefix)
			linePrefix = rawLine[:idx+len(exportPrefix)]
			lineBody = rawLine[idx+len(exportPrefix):]
		}

		key, value, _ := strings.Cut(lineBody, "=")
		key = strings.TrimRight(key, " \t")
		_, marker, isQuoted := splitEnvValue(value)
		if isQuoted {
			outputLines = append(outputLines, rawLine)
			continue
		}

		resolved, kind, resolveErr := resolveEnvMarker(key, marker, isTTY)
		if resolveErr != nil {
			return cli.Wrap(1, resolveErr, "resolving %s", key)
		}
		printMarkerStatus(key, kind, "", "")
		switch kind {
		case "secret":
			secretCount++
			outputLines = append(outputLines, fmt.Sprintf("%s%s=%s", linePrefix, key, resolved))
		case "hash":
			hashCount++
			outputLines = append(outputLines, fmt.Sprintf("%s%s=%s", linePrefix, key, resolved))
		case "skip":
			skipCount++
			outputLines = append(outputLines, fmt.Sprintf("%s%s=", linePrefix, key))
		case "prompt":
			promptCount++
			outputLines = append(outputLines, fmt.Sprintf("%s%s=%s", linePrefix, key, resolved))
		default:
			outputLines = append(outputLines, rawLine)
		}
	}

	result := strings.Join(outputLines, "\n") + "\n"
	if isDryRun {
		fmt.Printf("\n%s--- dry run, would write: ---%s\n", c.Dim, c.Reset)
		fmt.Print(result)
		fmt.Printf("%s--- end ---%s\n", c.Dim, c.Reset)
		return nil
	}

	if err := fsutil.WritePrivateFile(outputPath, []byte(result)); err != nil {
		return cli.Wrap(1, err, "writing %s", outputPath)
	}

	fmt.Println()
	fmt.Printf("%sdone%s %s\n", c.Green, c.Reset, outputPath)
	fmt.Printf("  %d secret(s), %d hash(es), %d prompt(s), %d skipped\n", secretCount, hashCount, promptCount, skipCount)

	if _, err := os.Stat(".gitignore"); err == nil && !fsutil.IsEnvGitignored(".") {
		fmt.Println("")
		ui.StatusWarn(os.Stdout, ".env is not in .gitignore — add it before committing!")
	}

	steps := []string{
		"reta env check     Verify all keys are filled",
		"reta env list      Preview keys with masked values",
	}
	if _, err := os.Stat("Makefile"); err == nil {
		steps = append(steps, "make help          List available make targets")
	}
	ui.NextSteps(steps)
	return nil
}
