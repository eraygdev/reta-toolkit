package secrets

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	// IgnoreMarker skips inline false positives.
	IgnoreMarker = "check-secrets: ignore"
	// MaxScanBytes limits scanned file size.
	MaxScanBytes = fsutil.BytesPerMB
)

var sensitiveKeyFilenames = map[string]bool{
	"id_rsa":     true,
	"id_ed25519": true,
	"id_ecdsa":   true,
}

var sensitiveExts = map[string]bool{
	".pem": true,
	".key": true,
	".p12": true,
	".pfx": true,
}

type secretPattern struct {
	Label   string
	Pattern *regexp.Regexp
}

var secretPatterns = []secretPattern{
	{"Private key block", regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY-----`)},
	{"OpenAI API key", regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{24,}\b`)},
	{"Anthropic API key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`)},
	{"Google/Gemini API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{"GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})\b`)},
	{"AWS Access Key ID", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"Slack token", regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`)},
	{"Stripe live secret", regexp.MustCompile(`\bsk_live_[0-9A-Za-z]{20,}\b`)},
}

var secretPrefilters = []string{
	"PRIVATE KEY-----",
	"sk-",
	"AIza",
	"ghp_",
	"gho_",
	"ghu_",
	"ghs_",
	"ghr_",
	"github_pat_",
	"AKIA",
	"xox",
	"sk_live_",
}

func hasSecretCandidate(s string) bool {
	for _, needle := range secretPrefilters {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

type leakFinding struct {
	Rel   string
	Line  int
	Label string
}

func printHelp() {
	fmt.Println("Usage: reta check-secrets [--staged]")
	fmt.Println("")
	fmt.Println("Scan a project for tracked .env files and hardcoded secrets.")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  --staged      Scan only git staged changes (for pre-commit hooks)")
	fmt.Println("  -h, --help    Show this help message")
}

func isGitRepo(root string) bool {
	return fsutil.IsGitRepo(root)
}

func gitToplevel(root string) string {
	if top, ok := fsutil.GitToplevel(root); ok {
		return top
	}
	return root
}

func splitNullStrings(raw []byte) []string {
	parts := bytes.Split(raw, []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	return out
}

func gitTrackedFiles(root string) []string {
	cmd := exec.Command("git", "-C", root, "ls-files", "-z")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	rels := splitNullStrings(out)
	paths := make([]string, 0, len(rels))
	for _, r := range rels {
		paths = append(paths, filepath.Join(root, filepath.FromSlash(r)))
	}
	return paths
}

func gitStagedFiles(root string) []string {
	cmd := exec.Command("git", "-C", root, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return splitNullStrings(out)
}

func readStagedBlob(root, relPosix string) ([]byte, bool) {
	cmd := exec.Command("git", "-C", root, "show", ":"+relPosix)
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	return out, true
}

func walkProjectFiles(root string) ([]string, []string) {
	var files []string
	var warnings []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("accessing %s: %v", p, err))
			return nil
		}
		if d.IsDir() {
			if p != root && (fsutil.IsIgnoredVCSOrBuildDir(d.Name()) || fsutil.IsTestDir(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = p
		}
		if fsutil.IsTestPath(filepath.ToSlash(rel)) {
			return nil
		}
		files = append(files, p)
		return nil
	})
	return files, warnings
}

func checkGitignore(root string, isRepo bool) (bool, string) {
	if isRepo {
		cmd := exec.Command("git", "-C", root, "check-ignore", "-q", ".env")
		if err := cmd.Run(); err == nil {
			return true, ".env is ignored in .gitignore"
		}
	}

	if _, err := os.Stat(filepath.Join(root, ".gitignore")); err != nil {
		return false, ".gitignore not found"
	}
	if fsutil.IsEnvGitignored(root) {
		return true, ".env is ignored in .gitignore"
	}
	return false, ".env is not listed in .gitignore"
}

func isSensitiveKeyFile(p string) bool {
	base := filepath.Base(p)
	if fsutil.IsExportArtifactFile(base) || fsutil.IsEnvTemplateFile(base) {
		return false
	}
	if sensitiveKeyFilenames[base] {
		return true
	}
	return sensitiveExts[strings.ToLower(filepath.Ext(base))]
}

func isSensitivePath(p string) bool {
	base := filepath.Base(p)
	if fsutil.IsExportArtifactFile(base) || fsutil.IsEnvTemplateFile(base) {
		return false
	}
	if fsutil.IsEnvSecretFile(base) {
		return true
	}
	return isSensitiveKeyFile(p)
}

func scanText(relPosix, text string) []leakFinding {
	text = strings.TrimPrefix(text, fsutil.UTF8BOM)
	if !hasSecretCandidate(text) {
		return nil
	}
	var findings []leakFinding
	lineNum := 0
	for len(text) > 0 {
		lineNum++
		nl := strings.IndexByte(text, '\n')
		var line string
		if nl < 0 {
			line = text
			text = ""
		} else {
			line = text[:nl]
			text = text[nl+1:]
		}
		line = strings.TrimSuffix(line, "\r")
		if strings.Contains(line, IgnoreMarker) || !hasSecretCandidate(line) {
			continue
		}
		for _, sp := range secretPatterns {
			if sp.Pattern.MatchString(line) {
				findings = append(findings, leakFinding{
					Rel:   relPosix,
					Line:  lineNum,
					Label: sp.Label,
				})
				break
			}
		}
	}
	return findings
}

func readFileLimited(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, nil
	}
	buf := make([]byte, info.Size()+1)
	total := 0
	for total < len(buf) {
		n, readErr := f.Read(buf[total:])
		total += n
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("reading %s: %w", path, readErr)
		}
	}
	if total == len(buf) {
		rest, readErr := io.ReadAll(io.LimitReader(f, maxBytes-int64(total)+1))
		if readErr != nil {
			return nil, fmt.Errorf("reading %s: %w", path, readErr)
		}
		buf = append(buf[:total], rest...)
		total = len(buf)
	}
	if int64(total) > maxBytes {
		return nil, nil
	}
	return buf[:total], nil
}

func scanNonSensitiveRel(path, relPosix string) ([]leakFinding, error) {
	if fsutil.IsTestPath(relPosix) {
		return nil, nil
	}
	fileBytes, err := readFileLimited(path, MaxScanBytes)
	if err != nil || len(fileBytes) == 0 || fsutil.IsBinaryBytes(fileBytes) {
		return nil, err
	}
	return scanText(relPosix, unsafe.String(unsafe.SliceData(fileBytes), len(fileBytes))), nil
}

func scanFile(path, root string) ([]leakFinding, error) {
	if isSensitivePath(path) {
		return nil, nil
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = path
	}
	return scanNonSensitiveRel(path, filepath.ToSlash(rel))
}

func scanStagedBlob(root, relPosix string) []leakFinding {
	base := filepath.Base(filepath.FromSlash(relPosix))
	if fsutil.IsExportArtifactFile(base) || fsutil.IsEnvTemplateFile(base) || isSensitivePath(relPosix) || fsutil.IsTestPath(relPosix) {
		return nil
	}
	raw, ok := readStagedBlob(root, relPosix)
	if !ok || len(raw) > MaxScanBytes || fsutil.IsBinaryBytes(raw) {
		return nil
	}
	return scanText(relPosix, string(raw))
}

type scanOutcome struct {
	sensitive    []string
	leaks        []leakFinding
	warnings     int
	scannedCount int
}

func collectStagedLeaks(scanRoot string) scanOutcome {
	stagedFiles := gitStagedFiles(scanRoot)
	var out scanOutcome
	out.scannedCount = len(stagedFiles)
	for _, relPosix := range stagedFiles {
		if isSensitivePath(relPosix) {
			out.sensitive = append(out.sensitive, relPosix)
		}
		out.leaks = append(out.leaks, scanStagedBlob(scanRoot, relPosix)...)
	}
	return out
}

func collectTrackedLeaks(root string) scanOutcome {
	tracked := gitTrackedFiles(root)
	var out scanOutcome
	out.scannedCount = len(tracked)
	for _, p := range tracked {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = p
		}
		relPosix := filepath.ToSlash(rel)
		if isSensitivePath(p) {
			out.sensitive = append(out.sensitive, relPosix)
			continue
		}
		findings, scanErr := scanNonSensitiveRel(p, relPosix)
		if scanErr != nil {
			ui.StatusWarn(os.Stdout, scanErr.Error())
			out.warnings++
			continue
		}
		out.leaks = append(out.leaks, findings...)
	}
	return out
}

func collectWorkingTreeLeaks(root string) scanOutcome {
	palette := ui.Colors()
	fmt.Printf("  %sNot a git repository; scanning working directory files%s\n", palette.Dim, palette.Reset)
	candidates, walkWarnings := walkProjectFiles(root)
	var out scanOutcome
	out.scannedCount = len(candidates)
	for _, w := range walkWarnings {
		ui.StatusWarn(os.Stdout, w)
		out.warnings++
	}
	for _, p := range candidates {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = p
		}
		relPosix := filepath.ToSlash(rel)
		if isSensitivePath(p) {
			if isSensitiveKeyFile(p) {
				out.sensitive = append(out.sensitive, relPosix)
			}
			continue
		}
		findings, scanErr := scanNonSensitiveRel(p, relPosix)
		if scanErr != nil {
			ui.StatusWarn(os.Stdout, scanErr.Error())
			out.warnings++
			continue
		}
		out.leaks = append(out.leaks, findings...)
	}
	return out
}

func printSensitiveResult(sensitive []string, isStaged bool) int {
	palette := ui.Colors()
	if len(sensitive) == 0 {
		if isStaged {
			ui.StatusOK(os.Stdout, "No sensitive files staged for commit")
		} else {
			ui.StatusOK(os.Stdout, "No sensitive files tracked by git")
		}
		return 0
	}
	label := "Sensitive file(s) tracked by git (%d):"
	if isStaged {
		label = "Sensitive file(s) staged for commit (%d):"
	}
	ui.StatusFail(os.Stdout, fmt.Sprintf(label, len(sensitive)))
	for _, rel := range sensitive {
		fmt.Printf("        - %s%s%s\n", palette.Cyan, rel, palette.Reset)
	}
	return len(sensitive)
}

// Run scans repository for secrets.
func Run(args []string) error {
	parser := cli.NewParser()
	var isStaged bool
	var shouldShowHelp bool
	parser.Bool(&isStaged, "staged", "")
	parser.Bool(&shouldShowHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if shouldShowHelp {
		printHelp()
		return nil
	}
	if len(pos) > 0 {
		return cli.Exit(2, "unexpected argument: %s", pos[0])
	}

	palette := ui.Colors()
	cwd, err := os.Getwd()
	if err != nil {
		return cli.Wrap(1, err, "resolving working directory")
	}
	root := paths.ResolveAbs(cwd)

	isRepo := isGitRepo(root)
	if isStaged && !isRepo {
		return cli.Exit(1, "--staged requires a git repository.")
	}

	sigRoot := root
	if isRepo {
		sigRoot = paths.ResolveAbs(gitToplevel(root))
	}
	if err := retasign.RequireSignature(sigRoot); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	scanRoot := root
	if isStaged {
		scanRoot = sigRoot
	}

	fmt.Printf("%scheck-secrets%s\n", palette.Bold, palette.Reset)
	fmt.Printf("  root: %s\n", scanRoot)
	if isStaged {
		fmt.Println("  mode: staged")
	}
	fmt.Println("")

	warnings := 0
	isGitignored, ignoreMsg := checkGitignore(sigRoot, isRepo)
	if isGitignored {
		ui.StatusOK(os.Stdout, ignoreMsg)
	} else {
		ui.StatusWarn(os.Stdout, ignoreMsg)
		warnings++
	}

	var outcome scanOutcome
	failures := 0
	switch {
	case isStaged:
		outcome = collectStagedLeaks(scanRoot)
		failures += printSensitiveResult(outcome.sensitive, true)
	case isRepo:
		outcome = collectTrackedLeaks(root)
		failures += printSensitiveResult(outcome.sensitive, false)
	default:
		outcome = collectWorkingTreeLeaks(root)
		if len(outcome.sensitive) > 0 {
			ui.StatusFail(os.Stdout, fmt.Sprintf("Sensitive key file(s) found (%d):", len(outcome.sensitive)))
			for _, rel := range outcome.sensitive {
				fmt.Printf("        - %s%s%s\n", palette.Cyan, rel, palette.Reset)
			}
			failures += len(outcome.sensitive)
		}
	}
	warnings += outcome.warnings

	if len(outcome.leaks) > 0 {
		ui.StatusFail(os.Stdout, fmt.Sprintf("Potential hardcoded secret(s) found (%d):", len(outcome.leaks)))
		for _, lk := range outcome.leaks {
			fmt.Printf("        - %s%s:%d%s (%s)\n", palette.Cyan, lk.Rel, lk.Line, palette.Reset, lk.Label)
		}
		failures += len(outcome.leaks)
	} else {
		ui.StatusOK(os.Stdout, fmt.Sprintf("No hardcoded secrets detected (%d files scanned)", outcome.scannedCount))
	}

	fmt.Println("")
	if failures > 0 {
		fmt.Printf("%sSummary:%s %d issue(s), %d warning(s)\n", palette.Red, palette.Reset, failures, warnings)
		var steps []string
		if len(outcome.sensitive) > 0 {
			if isStaged {
				steps = append(steps, "git reset HEAD <file>    Unstage sensitive file")
			} else {
				steps = append(steps, "git rm --cached <file>   Untrack sensitive file without deleting it locally")
			}
		}
		if len(outcome.leaks) > 0 {
			steps = append(steps, "Move secrets to .env, or add '# check-secrets: ignore' if false positive")
		}
		ui.NextSteps(steps)
		return cli.Exit(1, "")
	}

	fmt.Printf("%sSummary:%s clean (%d warning(s))\n", palette.Green, palette.Reset, warnings)
	return nil
}
