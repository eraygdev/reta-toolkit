package envfile

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

func printEnvHelp() {
	c := ui.Colors()
	fmt.Printf("%sreta env%s — inspect .env against .env.example\n", c.Bold, c.Reset)
	fmt.Println("")
	fmt.Println("Usage: reta env <command> [options]")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Printf("  %scheck%s    List keys missing or empty in .env\n", c.Cyan, c.Reset)
	fmt.Printf("  %slist%s     List keys in .env with masked values\n", c.Cyan, c.Reset)
	fmt.Printf("           Use %s--show%s to reveal values\n", c.Bold, c.Reset)
	fmt.Printf("  %sdiff%s     Compare keys between .env and .env.example\n", c.Cyan, c.Reset)
	fmt.Printf("  %ssync%s     Append missing keys from .env.example into .env\n", c.Cyan, c.Reset)
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Printf("  %s--env%s      Env file (default: .env)\n", c.Bold, c.Reset)
	fmt.Printf("  %s--example%s  Example file (default: .env.example)\n", c.Bold, c.Reset)
}

func dieMissing(path string, hints []string) {
	c := ui.Colors()
	ui.PrintError(os.Stderr, fmt.Sprintf("%s not found.", path))
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "Next steps:")
	for _, h := range hints {
		fmt.Fprintf(os.Stderr, "  %s%s%s\n", c.Bold, h, c.Reset)
	}
}

const minMaskThresholdLen = 3

type envCheckResult struct {
	missing []string
	empty   []string
}

type envDiffResult struct {
	onlyExample []string
	onlyEnv     []string
	commonCount int
}

type syncOptions struct {
	example  parsedEnv
	env      parsedEnv
	envPath  string
	isDryRun bool
}

func evaluateEnvCheck(example, env parsedEnv) envCheckResult {
	var res envCheckResult
	for _, k := range example.Order {
		v, ok := env.Values[k]
		if !ok {
			res.missing = append(res.missing, k)
		} else if v == "" {
			res.empty = append(res.empty, k)
		}
	}
	return res
}

func renderEnvCheck(res envCheckResult, totalKeys int) int {
	c := ui.Colors()
	if len(res.missing) == 0 && len(res.empty) == 0 {
		fmt.Printf("%sOK%s .env is in sync with .env.example (%d keys)\n", c.Green, c.Reset, totalKeys)
		return 0
	}
	if len(res.missing) > 0 {
		fmt.Printf("%sMissing%s in .env (%d):\n", c.Red, c.Reset, len(res.missing))
		for _, k := range res.missing {
			fmt.Printf("  %s%s%s\n", c.Cyan, k, c.Reset)
		}
	}
	if len(res.empty) > 0 {
		if len(res.missing) > 0 {
			fmt.Println("")
		}
		fmt.Printf("%sEmpty%s values in .env (%d):\n", c.Yellow, c.Reset, len(res.empty))
		for _, k := range res.empty {
			fmt.Printf("  %s%s%s\n", c.Cyan, k, c.Reset)
		}
	}
	fmt.Println("")
	fmt.Printf("%sHint:%s Fill these in .env, or ignore if not used.\n", c.Dim, c.Reset)
	return 1
}

func formatMaskedValue(val string, shouldShow bool, c ui.Palette) string {
	switch {
	case val == "":
		return fmt.Sprintf("%s(empty)%s", c.Dim, c.Reset)
	case shouldShow:
		return val
	case len(val) > minMaskThresholdLen:
		return "***"
	default:
		return "*"
	}
}

func cmdList(env parsedEnv, shouldShow bool) int {
	c := ui.Colors()
	if len(env.Values) == 0 {
		fmt.Println("No keys found in .env")
		return 1
	}

	keys := make([]string, 0, len(env.Values))
	width := 0
	for k := range env.Values {
		keys = append(keys, k)
		if len(k) > width {
			width = len(k)
		}
	}
	sort.Strings(keys)

	for _, k := range keys {
		fmt.Printf("  %s%-*s%s  %s\n", c.Cyan, width, k, c.Reset, formatMaskedValue(env.Values[k], shouldShow, c))
	}
	return 0
}

func evaluateEnvDiff(example, env parsedEnv) envDiffResult {
	var res envDiffResult
	for k := range example.Values {
		if _, ok := env.Values[k]; ok {
			res.commonCount++
		} else {
			res.onlyExample = append(res.onlyExample, k)
		}
	}
	for k := range env.Values {
		if _, ok := example.Values[k]; !ok {
			res.onlyEnv = append(res.onlyEnv, k)
		}
	}
	sort.Strings(res.onlyExample)
	sort.Strings(res.onlyEnv)
	return res
}

func renderEnvDiff(res envDiffResult) int {
	c := ui.Colors()
	if len(res.onlyExample) == 0 && len(res.onlyEnv) == 0 {
		fmt.Printf("%sOK%s .env and .env.example have identical keys (%d)\n", c.Green, c.Reset, res.commonCount)
		return 0
	}
	if len(res.onlyExample) > 0 {
		fmt.Printf("%sOnly in .env.example%s (%d):\n", c.Red, c.Reset, len(res.onlyExample))
		for _, k := range res.onlyExample {
			fmt.Printf("  - %s%s%s\n", c.Cyan, k, c.Reset)
		}
	}
	if len(res.onlyEnv) > 0 {
		if len(res.onlyExample) > 0 {
			fmt.Println("")
		}
		fmt.Printf("%sOnly in .env%s (%d):\n", c.Yellow, c.Reset, len(res.onlyEnv))
		for _, k := range res.onlyEnv {
			fmt.Printf("  + %s%s%s\n", c.Cyan, k, c.Reset)
		}
	}
	return 1
}

func missingExampleKeys(example, env parsedEnv) []string {
	var missing []string
	for _, k := range example.Order {
		if _, ok := env.Values[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}

func appendEnvLines(envPath string, newLines []string) error {
	existingBytes, err := os.ReadFile(envPath)
	if err != nil {
		return fmt.Errorf("reading %s: %w", envPath, err)
	}
	existing := string(existingBytes)
	prefix := ""
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		prefix = "\n"
	}
	if err := fsutil.WritePrivateFile(envPath, []byte(existing+prefix+strings.Join(newLines, "\n")+"\n")); err != nil {
		return err
	}
	return nil
}

func cmdSync(opts syncOptions) error {
	palette := ui.Colors()
	missing := missingExampleKeys(opts.example, opts.env)
	if len(missing) == 0 {
		fmt.Printf("%sOK%s .env already has all keys from .env.example (%d keys)\n", palette.Green, palette.Reset, len(opts.example.Order))
		return nil
	}

	isTTY := isStdinTTY()
	newLines := make([]string, 0, len(missing))
	for _, k := range missing {
		val := opts.example.RawValues[k]
		if opts.example.Quoted[k] {
			printMarkerStatus(k, "", "", "added")
			newLines = append(newLines, fmt.Sprintf("%s=%s", k, val))
			continue
		}
		resolved, kind, resolveErr := resolveEnvMarker(k, val, isTTY)
		if resolveErr != nil {
			return cli.Wrap(1, resolveErr, "resolving %s", k)
		}
		printMarkerStatus(k, kind, "", "added")
		newLines = append(newLines, fmt.Sprintf("%s=%s", k, resolved))
	}

	if opts.isDryRun {
		fmt.Printf("\n%s--- dry run, would append to %s: ---%s\n", palette.Dim, opts.envPath, palette.Reset)
		for _, ln := range newLines {
			fmt.Println(ln)
		}
		fmt.Printf("%s--- end ---%s\n", palette.Dim, palette.Reset)
		return nil
	}

	if err := appendEnvLines(opts.envPath, newLines); err != nil {
		return cli.Wrap(1, err, "updating %s", opts.envPath)
	}

	fmt.Println()
	fmt.Printf("%sdone%s synced %d key(s) into %s\n", palette.Green, palette.Reset, len(newLines), opts.envPath)
	return nil
}

// RunEnv inspects .env files.
func RunEnv(args []string) error {
	parser := cli.NewParser()
	envPath := ".env"
	examplePath := ".env.example"
	var shouldShow bool
	var isDryRun bool
	var showHelp bool

	parser.Bool(&showHelp, "help", "h")
	parser.Bool(&shouldShow, "show", "")
	parser.Bool(&isDryRun, "dry-run", "n")
	parser.String(&envPath, "env", "")
	parser.String(&examplePath, "example", "")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printEnvHelp()
		return nil
	}
	if len(pos) == 0 {
		printEnvHelp()
		return nil
	}

	cmd := pos[0]
	if len(pos) > 1 {
		return cli.Exit(2, "unexpected argument: %s", pos[1])
	}

	if cmd != "check" && cmd != "list" && cmd != "diff" && cmd != "sync" {
		return cli.Exit(2, "unknown subcommand '%s'.", cmd)
	}
	if err := retasign.RequireSignatureForPath(filepath.Dir(envPath)); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	if _, err := os.Stat(examplePath); err != nil {
		dieMissing(examplePath, []string{
			"reta init        Scaffold .env.example in this directory",
			"reta init-env    Then generate .env from it",
		})
		return cli.Exit(1, "")
	}

	if _, err := os.Stat(envPath); err != nil {
		dieMissing(envPath, []string{
			"reta init-env    Generate .env from .env.example",
		})
		return cli.Exit(1, "")
	}

	example, err := parseEnvFile(examplePath)
	if err != nil {
		return cli.Wrap(1, err, "reading %s", examplePath)
	}
	env, err := parseEnvFile(envPath)
	if err != nil {
		return cli.Wrap(1, err, "reading %s", envPath)
	}

	c := ui.Colors()
	if len(env.Duplicates) > 0 {
		fmt.Printf("%sWarning:%s duplicate keys in %s (%d): %s\n", c.Yellow, c.Reset, envPath, len(env.Duplicates), strings.Join(env.Duplicates, ", "))
		fmt.Printf("%sDuplicate keys cause inconsistent behavior across tools (docker, dotenv, bash). Keep only one definition per key.%s\n\n", c.Dim, c.Reset)
	}
	if len(example.Duplicates) > 0 {
		fmt.Printf("%sWarning:%s duplicate keys in %s (%d): %s\n\n", c.Yellow, c.Reset, examplePath, len(example.Duplicates), strings.Join(example.Duplicates, ", "))
	}

	fmt.Printf("%sreta env %s%s\n", c.Bold, cmd, c.Reset)
	fmt.Printf("  env:     %s\n", envPath)
	fmt.Printf("  example: %s\n", examplePath)
	fmt.Println()

	switch cmd {
	case "check":
		code := renderEnvCheck(evaluateEnvCheck(example, env), len(example.Order))
		if code == 0 {
			ui.NextSteps([]string{
				"reta env diff      Confirm .env.example keys match .env",
				"reta env list      Preview values with masking",
			})
		} else {
			ui.NextSteps([]string{
				"edit .env          Fill in the missing/empty keys above",
				"reta env check     Re-check after editing",
			})
		}
		if code != 0 {
			return cli.Exit(code, "")
		}
		return nil
	case "list":
		code := cmdList(env, shouldShow)
		if code == 0 {
			ui.NextSteps([]string{
				"reta env check     Verify all keys are set",
				"reta env diff      Compare against .env.example",
			})
		}
		if code != 0 {
			return cli.Exit(code, "")
		}
		return nil
	case "diff":
		code := renderEnvDiff(evaluateEnvDiff(example, env))
		if code == 0 {
			ui.NextSteps([]string{
				"reta env check     Ensure values are filled",
				"reta env list      Preview current values",
			})
		} else {
			ui.NextSteps([]string{
				"reta env sync      Append missing keys into .env",
				"reta env check     Re-verify after syncing",
			})
		}
		if code != 0 {
			return cli.Exit(code, "")
		}
		return nil
	case "sync":
		if syncErr := cmdSync(syncOptions{example: example, env: env, envPath: envPath, isDryRun: isDryRun}); syncErr != nil {
			return syncErr
		}
		if !isDryRun {
			ui.NextSteps([]string{
				"reta env check     Verify all keys are filled",
				"reta env list      Preview keys with masked values",
			})
		}
		return nil
	}
	return cli.Exit(1, "")
}
