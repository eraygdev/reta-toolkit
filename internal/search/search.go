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

func slicesEqual(first, second []string) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}

func jumpFile() string {
	p, err := paths.JumpFile()
	if err != nil {
		return ""
	}
	return p
}

func resolveHomePair() (home string, resolvedHome string, ok bool) {
	h, err := paths.HomeDir()
	if err != nil {
		return "", "", false
	}
	return filepath.Clean(h), paths.ResolveAbs(h), true
}

func isSkippedResolvedPath(resolved, resolvedHome string, hasHome bool) bool {
	var relPath string
	if hasHome && paths.IsWithinDir(resolvedHome, resolved, false) {
		if rel, relErr := filepath.Rel(resolvedHome, resolved); relErr == nil {
			relPath = filepath.ToSlash(rel)
		}
	}
	if relPath == "" {
		relPath = strings.TrimPrefix(filepath.ToSlash(resolved), "/")
		if strings.HasPrefix(relPath, "private/tmp/") || strings.HasPrefix(relPath, "private/var/") {
			relPath = relPath[len("private/"):]
		}
		if strings.HasPrefix(relPath, "tmp/") || strings.HasPrefix(relPath, "var/") {
			if slash := strings.IndexByte(relPath, '/'); slash >= 0 {
				relPath = relPath[slash+1:]
			}
		}
	}
	for len(relPath) > 0 {
		slash := strings.IndexByte(relPath, '/')
		var seg string
		if slash < 0 {
			seg = relPath
			relPath = ""
		} else {
			seg = relPath[:slash]
			relPath = relPath[slash+1:]
		}
		if scanSkipDirs[seg] {
			return true
		}
	}
	return false
}

func isSkippedPath(p string) bool {
	_, resolvedHome, hasHome := resolveHomePair()
	return isSkippedResolvedPath(paths.ResolveAbs(p), resolvedHome, hasHome)
}

func displayPathWithHome(rawPath, cleanHome, resolvedHome string, hasHome bool) string {
	if !hasHome {
		return rawPath
	}
	cleanPath := filepath.Clean(rawPath)
	for _, candidate := range [2]string{cleanHome, resolvedHome} {
		if candidate == "" {
			continue
		}
		if cleanPath == candidate {
			return "~"
		}
		prefix := candidate + string(filepath.Separator)
		if strings.HasPrefix(cleanPath, prefix) {
			return "~/" + filepath.ToSlash(strings.TrimPrefix(cleanPath, prefix))
		}
	}
	return cleanPath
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
	content := strings.Join(unique, "\n")
	if len(unique) > 0 {
		content += "\n"
	}
	return fsutil.WriteFileWithDir(rf, []byte(content), fsutil.DefaultFilePerm)
}

func promptAddSignature(dir string) (sigID string, isEOF bool, err error) {
	c := ui.Colors()
	ui.StatusWarn(os.Stderr, fmt.Sprintf("%s missing .retasign", dir))
	confirmed, eof := ui.ConfirmYesEOF(os.Stderr, "[y/N] Add signature? (No removes from cache) ")
	if eof {
		fmt.Fprintln(os.Stderr, "")
		return "", true, nil
	}
	if confirmed {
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

func loadAndValidateCache(shouldPromptMissing bool) ([]string, map[string]string) {
	rf := registryFile()
	idMap := make(map[string]string)
	if rf == "" {
		return nil, idMap
	}
	cacheBytes, err := os.ReadFile(rf)
	if err != nil {
		return nil, idMap
	}
	rawLines := strings.Split(strings.TrimSuffix(fsutil.NormalizeText(string(cacheBytes)), "\n"), "\n")
	if len(rawLines) == 1 && rawLines[0] == "" {
		rawLines = nil
	}

	var validPaths []string
	seen := make(map[string]bool)
	isDirty := false
	_, resolvedHome, hasHome := resolveHomePair()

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
		if seen[resolved] || isSkippedResolvedPath(resolved, resolvedHome, hasHome) {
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

		if !shouldPromptMissing {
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
	if isDirty || !slicesEqual(validPaths, rawStripped) {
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
	if changed || !slicesEqual(mergedPaths, projects) {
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
	if err := os.WriteFile(rf, []byte(content), fsutil.DefaultFilePerm); err != nil {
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
	return fsutil.WriteFileWithDir(rf, []byte(strings.Join(lines, "\n")+"\n"), fsutil.DefaultFilePerm)
}

func clearJump() error {
	jf := jumpFile()
	if jf == "" {
		return nil
	}
	if err := os.Remove(jf); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeJump(target string) error {
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		if rmErr := removeFromCache(target); rmErr != nil {
			ui.StatusWarn(os.Stderr, rmErr.Error())
		}
		return cli.Exit(1, "Directory not found: %s", target)
	}
	resolved := paths.ResolveAbs(target)
	if isSkippedPath(resolved) {
		if rmErr := removeFromCache(resolved); rmErr != nil {
			ui.StatusWarn(os.Stderr, rmErr.Error())
		}
		return cli.Exit(1, "Directory not found: %s", target)
	}
	if retasign.ReadSignatureID(resolved) == "" {
		sigID, isEOF, sigErr := promptAddSignature(resolved)
		if isEOF {
			return cli.Exit(1, "")
		}
		if sigErr != nil {
			return cli.Wrap(1, sigErr, "adding .retasign to %s", resolved)
		}
		if sigID == "" {
			if rmErr := removeFromCache(resolved); rmErr != nil {
				ui.StatusWarn(os.Stderr, rmErr.Error())
			}
			return cli.Exit(1, "")
		}
	}

	if err := ensureInCache(resolved); err != nil {
		return cli.Wrap(1, err, "updating project cache")
	}
	jf := jumpFile()
	if jf == "" {
		return cli.Exit(1, "resolving jump file path")
	}
	if err := fsutil.WriteFileWithDir(jf, []byte(resolved), fsutil.DefaultFilePerm); err != nil {
		return cli.Wrap(1, err, "writing jump file %s", jf)
	}
	fmt.Printf("Jumping to %s\n", resolved)
	return nil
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

	cleanHome, resolvedHome, hasHome := resolveHomePair()
	fmt.Fprintf(os.Stderr, "%sProjects:%s\n", c.Bold, c.Reset)
	for i, p := range projects {
		name := filepath.Base(p)
		rel := displayPathWithHome(p, cleanHome, resolvedHome, hasHome)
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
						return cli.Wrap(1, saveErr, "saving project registry")
					}
				}
			}
		}
	}

	if shouldRegister {
		return nil
	}

	if err := clearJump(); err != nil {
		return cli.Wrap(1, err, "clearing jump file")
	}
	searchDepth := config.SearchDepth()
	home, err := paths.HomeDir()
	if err != nil {
		return cli.Wrap(1, err, "resolving home directory")
	}

	if query != "" {
		status, matched := resolveQuery(query, projects)
		if status == "jump" {
			return writeJump(matched[0])
		}
		if status == "none" {
			discovered := scanHomeForProjects(home, searchDepth)
			projects, idMap = mergeDiscovered(projects, idMap, discovered)
			status, matched = resolveQuery(query, projects)
			if status == "jump" {
				return writeJump(matched[0])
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

	palette := ui.Colors()
	if len(projects) == 0 {
		fmt.Fprintf(os.Stderr, "%sNo projects found. Run 'reta init' in a project.%s\n", palette.Dim, palette.Reset)
		printDepthHint()
		return cli.Exit(1, "")
	}

	printProjectList(projects, idMap)
	fmt.Fprintln(os.Stderr, "")
	printDepthHint()

	fmt.Fprintf(os.Stderr, "\n%sSelect (1-%d, or q):%s ", palette.Bold, len(projects), palette.Reset)
	choice, err := ui.ReadLine()
	if err != nil && choice == "" {
		fmt.Fprintln(os.Stderr, "")
		return nil
	}
	choice = strings.TrimSpace(choice)
	if choice == "" || strings.ToLower(choice) == "q" {
		return nil
	}
	if idx, convErr := strconv.Atoi(choice); convErr == nil {
		posIdx := idx - 1
		if posIdx >= 0 && posIdx < len(projects) {
			return writeJump(projects[posIdx])
		}
	}

	return cli.Exit(1, "invalid selection")
}
