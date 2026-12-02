package search

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

var scanSkipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, ".cache": true, ".local": true, ".config": true,
	".Trash": true, "Trash": true, ".thumbnails": true, ".npm": true, ".yarn": true, ".pnpm-store": true,
	".cargo": true, ".rustup": true, ".go": true, ".m2": true, ".gradle": true, ".ivy2": true, ".sbt": true,
	".conda": true, ".pyenv": true, ".virtualenvs": true, ".rbenv": true, ".nvm": true, ".sdkman": true,
	".docker": true, ".kube": true, ".ssh": true, ".gnupg": true, ".pki": true, ".mozilla": true,
	".thunderbird": true, ".dbus": true, ".gvfs": true, ".var": true, "snap": true,
	"node_modules": true, "__pycache__": true, ".pytest_cache": true, ".mypy_cache": true,
	".ruff_cache": true, ".tox": true, ".nox": true, "venv": true, ".venv": true, "site-packages": true,
	"dist": true, "build": true, "target": true, "vendor": true, ".next": true, ".nuxt": true,
	".svelte-kit": true, ".astro": true, "coverage": true, "htmlcov": true, ".eggs": true,
	"exports": true, "backups": true, "logs": true, "tmp": true, "temp": true,
}

func printHelp() {
	fmt.Println("Usage: reta search [QUERY] [--register]")
	fmt.Println("")
	fmt.Println("Search and jump to reta projects (use 'rcd [query]').")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  --register    Register current directory")
	fmt.Println("  -h, --help    Show this help message")
}

func registryFile() string {
	p, err := paths.ProjectsFile()
	if err != nil {
		return ""
	}
	return p
}

const defaultProjectColWidth = 20

func jumpFile() string {
	p, err := paths.JumpFile()
	if err != nil {
		return ""
	}
	return p
}

func isSkippedPath(p string) bool {
	resolved := paths.ResolveAbs(p)
	home, err := paths.HomeDir()
	var parts []string
	if err == nil {
		homeResolved := paths.ResolveAbs(home)
		if rel, err := filepath.Rel(homeResolved, resolved); err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
			parts = strings.Split(filepath.ToSlash(rel), "/")
		}
	}
	if parts == nil {
		slashed := filepath.ToSlash(resolved)
		trimmed := strings.TrimPrefix(slashed, "/")
		rawParts := strings.Split(trimmed, "/")
		if len(rawParts) > 2 && rawParts[0] == "private" && (rawParts[1] == "tmp" || rawParts[1] == "var") {
			parts = rawParts[2:]
		} else if len(rawParts) > 1 && (rawParts[0] == "tmp" || rawParts[0] == "var") {
			parts = rawParts[1:]
		} else {
			parts = rawParts
		}
	}
	for _, part := range parts {
		if scanSkipDirs[part] {
			return true
		}
	}
	return false
}

func saveProjects(projectPaths []string) error {
	rf := registryFile()
	if rf == "" {
		return fmt.Errorf("resolving project registry path")
	}
	seen := make(map[string]bool)
	unique := make([]string, 0, len(projectPaths))
	for _, p := range projectPaths {
		rp := paths.ResolveAbs(p)
		if !seen[rp] {
			seen[rp] = true
			unique = append(unique, rp)
		}
	}
	sort.Strings(unique)
	if err := os.MkdirAll(filepath.Dir(rf), 0o755); err != nil {
		return fmt.Errorf("creating registry directory: %w", err)
	}
	content := strings.Join(unique, "\n")
	if len(unique) > 0 {
		content += "\n"
	}
	if err := os.WriteFile(rf, []byte(content), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", rf, err)
	}
	return nil
}

func promptAddSignature(dir string) (sigID string, isEOF bool, err error) {
	c := ui.Colors()
	ui.StatusWarn(os.Stderr, fmt.Sprintf("%s missing .retasign", dir))
	fmt.Fprint(os.Stderr, "[y/N] Add signature? (No removes from cache) ")
	ans, readErr := ui.ReadLine()
	if readErr != nil && ans == "" {
		fmt.Fprintln(os.Stderr, "")
		return "", true, nil
	}
	ans = strings.ToLower(strings.TrimSpace(ans))
	if ans == "y" || ans == "yes" {
		newSig, wErr := retasign.WriteSignature(dir)
		if wErr != nil {
			return "", false, wErr
		}
		ui.StatusOK(os.Stderr, fmt.Sprintf("added .retasign (%s)", newSig))
		return newSig, false, nil
	}
	fmt.Fprintf(os.Stderr, "  %sRemoved:%s %s\n", c.Dim, c.Reset, dir)
	return "", false, nil
}

func loadAndValidateCache(promptMissing bool) ([]string, map[string]string) {
	rf := registryFile()
	idMap := make(map[string]string)
	if rf == "" {
		return nil, idMap
	}
	data, err := os.ReadFile(rf)
	if err != nil {
		return nil, idMap
	}
	rawLines := strings.Split(strings.TrimSuffix(fsutil.NormalizeText(string(data)), "\n"), "\n")
	if len(rawLines) == 1 && rawLines[0] == "" {
		rawLines = nil
	}

	var validPaths []string
	seen := make(map[string]bool)
	isDirty := false

	for _, line := range rawLines {
		stripped := strings.TrimSpace(line)
		if stripped == "" {
			isDirty = true
			continue
		}
		info, err := os.Stat(stripped)
		if err != nil || !info.IsDir() {
			isDirty = true
			continue
		}
		resolved := paths.ResolveAbs(stripped)
		if seen[resolved] || isSkippedPath(resolved) {
			isDirty = true
			continue
		}

		sigID := retasign.ReadSignatureID(resolved)
		if sigID != "" {
			seen[resolved] = true
			validPaths = append(validPaths, resolved)
			idMap[resolved] = sigID
			continue
		}

		if !promptMissing {
			isDirty = true
			continue
		}

		newSig, isEOF, sigErr := promptAddSignature(resolved)
		if isEOF {
			seen[resolved] = true
			validPaths = append(validPaths, resolved)
			idMap[resolved] = "rid?r"
			continue
		}
		if sigErr == nil && newSig != "" {
			seen[resolved] = true
			validPaths = append(validPaths, resolved)
			idMap[resolved] = newSig
		} else {
			isDirty = true
		}
	}

	sort.Strings(validPaths)
	rawStripped := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		rawStripped = append(rawStripped, strings.TrimSpace(ln))
	}
	isSame := len(validPaths) == len(rawStripped)
	if isSame {
		for i := range validPaths {
			if validPaths[i] != rawStripped[i] {
				isSame = false
				break
			}
		}
	}
	if isDirty || !isSame {
		if err := saveProjects(validPaths); err != nil {
			ui.StatusWarn(os.Stderr, err.Error())
		}
	}
	return validPaths, idMap
}

func scanHomeForProjects(root string, maxDepth int) map[string]string {
	found := make(map[string]string)
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() || maxDepth < 1 {
		return found
	}

	type frame struct {
		path  string
		depth int
	}
	stack := []frame{{path: root, depth: 0}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		nextDepth := cur.depth + 1
		if nextDepth > maxDepth {
			continue
		}
		entries, err := os.ReadDir(cur.path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if scanSkipDirs[name] {
				continue
			}
			if cur.depth == 0 {
				if runtime.GOOS == "darwin" && name == "Library" {
					continue
				}
				if runtime.GOOS == "windows" && strings.EqualFold(name, "AppData") {
					continue
				}
			}
			if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
				continue
			}
			subPath := filepath.Join(cur.path, entry.Name())
			if sigID := retasign.ReadSignatureID(subPath); sigID != "" {
				found[paths.ResolveAbs(subPath)] = sigID
			}
			if nextDepth < maxDepth {
				stack = append(stack, frame{path: subPath, depth: nextDepth})
			}
		}
	}
	return found
}

func mergeDiscovered(projects []string, idMap map[string]string, discovered map[string]string) ([]string, map[string]string) {
	changed := false
	mergedMap := make(map[string]string, len(idMap)+len(discovered))
	for k, v := range idMap {
		mergedMap[k] = v
	}
	for p, sig := range discovered {
		if _, exists := mergedMap[p]; !exists {
			changed = true
		}
		mergedMap[p] = sig
	}

	mergedPaths := make([]string, 0, len(mergedMap))
	for p := range mergedMap {
		mergedPaths = append(mergedPaths, p)
	}
	sort.Strings(mergedPaths)

	same := len(mergedPaths) == len(projects)
	if same {
		for i := range mergedPaths {
			if mergedPaths[i] != projects[i] {
				same = false
				break
			}
		}
	}
	if changed || !same {
		if err := saveProjects(mergedPaths); err != nil {
			ui.StatusWarn(os.Stderr, err.Error())
		}
	}
	return mergedPaths, mergedMap
}

// RegisterDir caches signed project directory.
func RegisterDir(dir string) {
	projects, idMap := loadAndValidateCache(false)
	resolved := paths.ResolveAbs(dir)
	if isSkippedPath(resolved) {
		return
	}
	sigID := retasign.ReadSignatureID(resolved)
	if sigID == "" {
		return
	}
	if _, exists := idMap[resolved]; exists {
		return
	}
	idMap[resolved] = sigID
	projects = append(projects, resolved)
	if err := saveProjects(projects); err != nil {
		ui.StatusWarn(os.Stderr, err.Error())
	}
}

func removeFromCache(target string) error {
	rf := registryFile()
	if rf == "" {
		return nil
	}
	rawBytes, err := os.ReadFile(rf)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reading %s: %w", rf, err)
	}
	var kept []string
	for _, raw := range strings.Split(string(rawBytes), "\n") {
		entry := strings.TrimSpace(raw)
		if entry != "" && entry != target {
			kept = append(kept, entry)
		}
	}
	content := strings.Join(kept, "\n")
	if len(kept) > 0 {
		content += "\n"
	}
	if err := os.WriteFile(rf, []byte(content), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", rf, err)
	}
	return nil
}

func ensureInCache(target string) error {
	rf := registryFile()
	if rf == "" {
		return fmt.Errorf("resolving project registry path")
	}
	resolved := paths.ResolveAbs(target)
	seen := make(map[string]bool)
	var lines []string
	rawBytes, err := os.ReadFile(rf)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("reading %s: %w", rf, err)
	}
	for _, raw := range strings.Split(string(rawBytes), "\n") {
		entry := strings.TrimSpace(raw)
		if entry != "" && !seen[entry] {
			seen[entry] = true
			lines = append(lines, entry)
		}
	}
	if seen[resolved] {
		return nil
	}
	lines = append(lines, resolved)
	sort.Strings(lines)
	if err := os.MkdirAll(filepath.Dir(rf), 0o755); err != nil {
		return fmt.Errorf("creating registry directory: %w", err)
	}
	if err := os.WriteFile(rf, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", rf, err)
	}
	return nil
}

func clearJump() error {
	jf := jumpFile()
	if jf == "" {
		return nil
	}
	if err := os.Remove(jf); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clearing jump file %s: %w", jf, err)
	}
	return nil
}

func writeJump(target string) bool {
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		ui.PrintError(os.Stderr, fmt.Sprintf("Directory not found: %s", target))
		if rmErr := removeFromCache(target); rmErr != nil {
			ui.StatusWarn(os.Stderr, rmErr.Error())
		}
		return false
	}
	resolved := paths.ResolveAbs(target)
	if isSkippedPath(resolved) {
		ui.PrintError(os.Stderr, fmt.Sprintf("Directory not found: %s", target))
		if rmErr := removeFromCache(target); rmErr != nil {
			ui.StatusWarn(os.Stderr, rmErr.Error())
		}
		return false
	}
	if retasign.ReadSignatureID(resolved) == "" {
		sigID, isEOF, sigErr := promptAddSignature(resolved)
		if isEOF {
			return false
		}
		if sigErr != nil {
			ui.PrintError(os.Stderr, sigErr.Error())
			return false
		}
		if sigID == "" {
			if rmErr := removeFromCache(resolved); rmErr != nil {
				ui.StatusWarn(os.Stderr, rmErr.Error())
			}
			return false
		}
	}

	if err := ensureInCache(resolved); err != nil {
		ui.PrintError(os.Stderr, err.Error())
		return false
	}
	jf := jumpFile()
	if jf == "" {
		ui.PrintError(os.Stderr, "resolving jump file path")
		return false
	}
	if err := os.MkdirAll(filepath.Dir(jf), 0o755); err != nil {
		ui.PrintError(os.Stderr, fmt.Sprintf("creating jump directory: %v", err))
		return false
	}
	if err := os.WriteFile(jf, []byte(resolved), 0o644); err != nil {
		ui.PrintError(os.Stderr, fmt.Sprintf("writing %s: %v", jf, err))
		return false
	}
	fmt.Printf("Jumping to %s\n", resolved)
	return true
}

func printDepthHint() {
	ui.PrintDim(os.Stderr, "Missing a project? Increase depth: reta config search-depth <N>")
}

func printProjectList(projects []string, idMap map[string]string) {
	c := ui.Colors()
	counts := make(map[string]int)
	for _, p := range projects {
		counts[filepath.Base(p)]++
	}

	colWidth := defaultProjectColWidth
	for _, p := range projects {
		name := filepath.Base(p)
		w := utf8.RuneCountInString(name)
		if counts[name] > 1 {
			w += utf8.RuneCountInString(idMap[p])
		}
		if w > colWidth {
			colWidth = w
		}
	}

	fmt.Fprintf(os.Stderr, "%sProjects:%s\n", c.Bold, c.Reset)
	for i, p := range projects {
		name := filepath.Base(p)
		rel := paths.DisplayPath(p)
		label := name
		visLen := utf8.RuneCountInString(name)
		if counts[name] > 1 {
			sigID := idMap[p]
			label = fmt.Sprintf("%s%s%s%s", name, c.Dim, sigID, c.Reset)
			visLen += utf8.RuneCountInString(sigID)
		}
		pad := colWidth - visLen
		if pad < 1 {
			pad = 1
		}
		fmt.Fprintf(os.Stderr, "  %s%2d)%s %s%s  %s%s%s\n", c.Cyan, i+1, c.Reset, label, strings.Repeat(" ", pad), c.Dim, rel, c.Reset)
	}
}

func resolveQuery(query string, projects []string) (string, []string) {
	if idx, err := strconv.Atoi(query); err == nil {
		pos := idx - 1
		if pos >= 0 && pos < len(projects) {
			return "jump", []string{projects[pos]}
		}
		return "none", nil
	}

	qLow := strings.ToLower(query)
	var exact, partial []string
	for _, p := range projects {
		baseLow := strings.ToLower(filepath.Base(p))
		if baseLow == qLow {
			exact = append(exact, p)
		} else if strings.Contains(baseLow, qLow) {
			partial = append(partial, p)
		}
	}
	if len(exact) >= 1 {
		return "jump", []string{exact[0]}
	}
	if len(partial) == 1 {
		return "jump", []string{partial[0]}
	}
	if len(partial) > 1 {
		return "menu", partial
	}
	return "none", nil
}

// Run executes reta search.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldRegister bool
	var showHelp bool
	parser.Bool(&shouldRegister, "register", "")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	query := ""
	if len(pos) == 1 {
		query = pos[0]
	} else if len(pos) > 1 {
		return cli.Exit(2, "unexpected argument: %s", pos[1])
	}

	projects, idMap := loadAndValidateCache(!shouldRegister)
	if cwd, err := os.Getwd(); err == nil {
		resolved := paths.ResolveAbs(cwd)
		if !isSkippedPath(resolved) {
			if sigID := retasign.ReadSignatureID(resolved); sigID != "" {
				if _, exists := idMap[resolved]; !exists {
					idMap[resolved] = sigID
					projects = append(projects, resolved)
					sort.Strings(projects)
					if saveErr := saveProjects(projects); saveErr != nil {
						return cli.Wrap(1, saveErr, "")
					}
				}
			}
		}
	}

	if shouldRegister {
		return nil
	}

	if err := clearJump(); err != nil {
		return cli.Wrap(1, err, "")
	}
	searchDepth := config.SearchDepth()
	home, err := paths.HomeDir()
	if err != nil {
		return cli.Wrap(1, err, "")
	}

	if query != "" {
		status, matched := resolveQuery(query, projects)
		if status == "jump" {
			if writeJump(matched[0]) {
				return nil
			}
			return cli.Exit(1, "")
		}
		if status == "none" {
			discovered := scanHomeForProjects(home, searchDepth)
			projects, idMap = mergeDiscovered(projects, idMap, discovered)
			status, matched = resolveQuery(query, projects)
			if status == "jump" {
				if writeJump(matched[0]) {
					return nil
				}
				return cli.Exit(1, "")
			}
		}
		if status == "menu" {
			projects = matched
		} else {
			fmt.Fprintf(os.Stderr, "No project matching '%s'.\n", query)
			printDepthHint()
			return cli.Exit(1, "")
		}
	} else {
		discovered := scanHomeForProjects(home, searchDepth)
		projects, idMap = mergeDiscovered(projects, idMap, discovered)
	}

	c := ui.Colors()
	if len(projects) == 0 {
		fmt.Fprintf(os.Stderr, "%sNo projects found. Run 'reta init' in a project.%s\n", c.Dim, c.Reset)
		printDepthHint()
		return cli.Exit(1, "")
	}

	printProjectList(projects, idMap)
	fmt.Fprintln(os.Stderr, "")
	printDepthHint()

	fmt.Fprintf(os.Stderr, "\n%sSelect (1-%d, or q):%s ", c.Bold, len(projects), c.Reset)
	choice, err := ui.ReadLine()
	if err != nil && choice == "" {
		fmt.Fprintln(os.Stderr, "")
		return nil
	}
	choice = strings.TrimSpace(choice)
	if choice == "" || strings.ToLower(choice) == "q" {
		return nil
	}
	if idx, err := strconv.Atoi(choice); err == nil {
		posIdx := idx - 1
		if posIdx >= 0 && posIdx < len(projects) {
			if writeJump(projects[posIdx]) {
				return nil
			}
			return cli.Exit(1, "")
		}
	}

	fmt.Fprintln(os.Stderr, "Invalid selection.")
	return cli.Exit(1, "")
}
