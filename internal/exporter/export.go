package exporter

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	defaultMaxFileSize = "2M"
	defaultWarnMB      = "0.8"
	bytesPerKiB        = 1024
	// DetailedHeading marks detailed .exportignore section.
	DetailedHeading = "# DETAILED (omitted from content, listed with byte size)"
	// HiddenHeading marks hidden .exportignore section.
	HiddenHeading        = "# HIDDEN (completely omitted — no filename, no byte size)"
	maxLatinExtRune      = 0x024F
	emojiZWJ             = 0x200D
	emojiVSMin           = 0xFE00
	emojiVSMax           = 0xFE0F
	emojiSkinMin         = 0x1F3FB
	emojiSkinMax         = 0x1F3FF
	gptSubwordBaseLen    = 5
	gptSubwordCharStep   = 4.8
	gptDigitChunkSize    = 3
	gptSingleDigitGap    = 2
	nonFirstSegBase      = 0.85
	latinExtGPTWeight    = 0.12
	latinExtGeminiWeight = 0.08
	latinExtClaudeWeight = 0.32
	otherScriptGPTCost   = 0.85
	otherScriptGemCost   = 0.75
	otherScriptClaude    = 1.15
)

var includeExt = map[string]bool{
	".py": true, ".pyi": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".ts": true, ".tsx": true, ".vue": true, ".svelte": true, ".astro": true,
	".go": true, ".rs": true, ".java": true, ".kt": true, ".kts": true, ".scala": true,
	".groovy": true, ".rb": true, ".php": true, ".cs": true, ".fs": true, ".vb": true,
	".cpp": true, ".cc": true, ".cxx": true, ".c": true, ".h": true, ".hpp": true, ".hxx": true, ".hh": true,
	".swift": true, ".m": true, ".mm": true, ".lua": true, ".pl": true, ".r": true, ".R": true,
	".jl": true, ".dart": true, ".ex": true, ".exs": true, ".erl": true,
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".ps1": true, ".psm1": true,
	".json": true, ".jsonc": true, ".json5": true, ".yml": true, ".yaml": true, ".toml": true,
	".ini": true, ".cfg": true, ".conf": true, ".config": true, ".xml": true, ".plist": true, ".properties": true,
	".mk": true, ".mak": true, ".cmake": true, ".gradle": true,
	".md": true, ".markdown": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true, ".asciidoc": true,
	".html": true, ".htm": true, ".xhtml": true, ".css": true, ".scss": true, ".sass": true, ".less": true,
	".sql": true, ".graphql": true, ".gql": true, ".proto": true, ".prisma": true,
	".service": true, ".socket": true, ".timer": true, ".target": true, ".mount": true,
	".nginx": true, ".apache": true, ".htaccess": true,
	".nvmrc": true, ".python-version": true, ".ruby-version": true, ".node-version": true,
	".tool-versions": true, ".terraform-version": true,
}

var includeNames = map[string]bool{
	"Dockerfile": true, "Containerfile": true, "Makefile": true, "makefile": true, "GNUmakefile": true,
	"Justfile": true, "justfile": true, "Taskfile.yml": true, "Taskfile.yaml": true, "Vagrantfile": true,
	"Brewfile": true, "Gemfile": true, "Rakefile": true, "requirements.txt": true, "requirements-dev.txt": true,
	"pyproject.toml": true, "Pipfile": true, "setup.py": true, "setup.cfg": true, "tox.ini": true,
	".python-version": true, "package.json": true, "tsconfig.json": true, "jsconfig.json": true,
	".npmrc": true, ".nvmrc": true, ".yarnrc": true, "Cargo.toml": true, "go.mod": true,
	"LICENSE": true, "LICENCE": true, "COPYING": true, "NOTICE": true, "VERSION": true, "CHANGELOG": true,
	"AUTHORS": true, "MAINTAINERS": true, ".env.example": true, ".env.sample": true, ".env.template": true,
	".gitkeep": true, ".keep": true, ".pre-commit-config.yaml": true, ".editorconfig": true, ".prettierrc": true,
	".prettierignore": true, ".eslintrc": true, ".eslintrc.js": true, ".eslintrc.json": true, ".stylelintrc": true,
	"docker-compose.yml": true, "docker-compose.yaml": true, "compose.yml": true, "compose.yaml": true,
	"Procfile": true, "fly.toml": true, "netlify.toml": true, "vercel.json": true,
	".dockerignore": true, ".gitignore": true, ".gitattributes": true, ".gitmodules": true,
	"AGENTS.md": true, "CLAUDE.md": true,
}

var excludeNames = map[string]bool{
	".env": true, ".env.local": true, ".env.production": true, ".env.prod": true,
	".env.dev": true, ".env.test": true, ".env.staging": true, ".env.development": true,
	"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true, "bun.lockb": true,
	"poetry.lock": true, "Pipfile.lock": true, "uv.lock": true, "Cargo.lock": true,
	"composer.lock": true, "Gemfile.lock": true, "go.sum": true,
	"project_export.md": true, "project_export.txt": true,
}

var hiddenDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, ".vscode": true, ".idea": true, ".fleet": true, ".nova": true,
	"__pycache__": true, "venv": true, ".venv": true, "env": true, ".env": true,
	".pytest_cache": true, ".mypy_cache": true, ".ruff_cache": true, ".tox": true, ".nox": true,
	".eggs": true, ".coverage": true, "build": true, "dist": true, "htmlcov": true, "coverage": true,
	".nyc_output": true, "node_modules": true, ".next": true, ".nuxt": true, ".svelte-kit": true,
	".astro": true, "out": true, ".turbo": true, ".parcel-cache": true, ".vercel": true, ".netlify": true,
	".cache": true, "playwright-report": true, "target": true, "vendor": true, ".gradle": true,
	"gradle": true, ".m2": true, "Pods": true,
}

var summaryDirs = map[string]bool{
	"data": true, "datasets": true, "raw": true, "processed": true, "models": true, "checkpoints": true,
	"weights": true, "assets": true, "media": true, "backups": true, "exports": true,
	"reports": true, "logs": true, "notebooks": true, "mlruns": true, "mlartifacts": true,
	"faster-whisper-tiny": true, "piper-data": true, "tmp": true, "temp": true,
}

var excludeExt = map[string]bool{
	".pyc": true, ".pyo": true, ".pyd": true, ".so": true, ".dll": true, ".dylib": true, ".exe": true,
	".o": true, ".a": true, ".lib": true, ".obj": true, ".class": true, ".jar": true, ".war": true, ".ear": true,
	".dsym": true, ".map": true, ".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".bmp": true,
	".webp": true, ".tiff": true, ".svg": true, ".ico": true, ".heic": true, ".raw": true,
	".mp4": true, ".mov": true, ".avi": true, ".webm": true, ".mkv": true, ".flv": true, ".wmv": true,
	".mp3": true, ".wav": true, ".flac": true, ".ogg": true, ".m4a": true, ".aac": true, ".wma": true,
	".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".eot": true,
	".pt": true, ".pth": true, ".onnx": true, ".pkl": true, ".joblib": true, ".h5": true, ".keras": true,
	".tflite": true, ".pb": true, ".ckpt": true, ".safetensors": true, ".gguf": true, ".ggml": true,
	".csv": true, ".tsv": true, ".parquet": true, ".feather": true, ".arff": true, ".npy": true, ".npz": true,
	".bin": true, ".dat": true, ".hdf5": true, ".zip": true, ".tar": true, ".gz": true, ".bz2": true,
	".xz": true, ".7z": true, ".rar": true, ".zst": true, ".pdf": true, ".docx": true, ".xlsx": true,
	".pptx": true, ".odt": true, ".ods": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".mdb": true,
	".pem": true, ".key": true, ".crt": true, ".cer": true, ".p12": true, ".pfx": true, ".der": true,
	".lock": true, ".log": true, ".bak": true, ".tmp": true, ".swp": true, ".swo": true, ".orig": true, ".rej": true,
}

var langMap = map[string]string{
	".py": "python", ".pyi": "python", ".js": "javascript", ".jsx": "jsx", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".tsx": "tsx", ".vue": "vue", ".svelte": "svelte", ".astro": "astro",
	".go": "go", ".rs": "rust", ".java": "java", ".kt": "kotlin", ".kts": "kotlin", ".scala": "scala",
	".groovy": "groovy", ".rb": "ruby", ".php": "php", ".cs": "csharp", ".fs": "fsharp", ".vb": "vbnet",
	".cpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".c": "c", ".h": "c", ".hpp": "cpp", ".hxx": "cpp", ".hh": "cpp",
	".swift": "swift", ".m": "objectivec", ".mm": "objectivec", ".lua": "lua", ".pl": "perl", ".r": "r", ".R": "r",
	".jl": "julia", ".dart": "dart", ".ex": "elixir", ".exs": "elixir", ".erl": "erlang",
	".sh": "bash", ".bash": "bash", ".zsh": "bash", ".fish": "fish", ".ps1": "powershell", ".psm1": "powershell",
	".json": "json", ".jsonc": "jsonc", ".json5": "json5", ".yml": "yaml", ".yaml": "yaml", ".toml": "toml",
	".ini": "ini", ".cfg": "ini", ".conf": "nginx", ".config": "xml", ".properties": "properties",
	".xml": "xml", ".plist": "xml", ".mk": "makefile", ".mak": "makefile", ".cmake": "cmake", ".gradle": "groovy",
	".md": "markdown", ".markdown": "markdown", ".mdx": "mdx", ".txt": "text", ".rst": "rst",
	".adoc": "asciidoc", ".asciidoc": "asciidoc", ".html": "html", ".htm": "html", ".xhtml": "html",
	".css": "css", ".scss": "scss", ".sass": "sass", ".less": "less", ".sql": "sql",
	".graphql": "graphql", ".gql": "graphql", ".proto": "protobuf", ".prisma": "prisma",
	".service": "ini", ".socket": "ini", ".timer": "ini", ".target": "ini", ".mount": "ini",
}

type sizedPath struct {
	Path string
	Size int64
}

type validFile struct {
	Path    string
	Content string
}

// ExportIgnoreRules stores .exportignore patterns.
type ExportIgnoreRules struct {
	Detailed []string
	Hidden   []string
}

var (
	exportIgnoreHeadingRE = regexp.MustCompile(`(?i)^#\s*(?:===\s*)?(DETAILED|HIDDEN)(?:\s*===|\s*\(.*\)|\s*:.*)?\s*$`)
	codeExcludedDirs      = map[string]bool{
		"docs": true,
	}
)

type scanConfig struct {
	root         string
	include      []string
	exportignore ExportIgnoreRules
	skipAbs      string
	codeOnly     bool
}

type segmentInput struct {
	length       int
	latinExt     int
	otherScript  int
	isFirst      bool
	isAfterCamel bool
}

type exportRenderInput struct {
	root       string
	totalFiles int
	valid      []validFile
	skipped    []sizedPath
	summaries  []sizedPath
}

func printHelp() {
	fmt.Println("Usage: reta export [options]")
	fmt.Println("")
	fmt.Println("Export project source files into a single markdown file for AI context.")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  -r, --root DIR        Project root directory (default: .)")
	fmt.Println("  -d, --dir DIR         Output directory (default: exports)")
	fmt.Println("  -o, --output FILE     Explicit output markdown path")
	fmt.Println("      --max-size SIZE   Max file size to include (default: 2M)")
	fmt.Println("      --include GLOB    Glob pattern to filter files (repeatable)")
	fmt.Println("      --code            Exclude test files/dirs and documentation")
	fmt.Println("      --warn-mb NUM     Warn if total exported MB exceeds NUM (default: 0.8)")
	fmt.Println("      --clean           Remove existing export file before regenerating")
	fmt.Println("      --clean-exports   Remove all files inside exports/ (with confirmation)")
	fmt.Println("  -h, --help            Show this help message")
}

func humanSize(n float64) string {
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if n < bytesPerKiB {
			return fmt.Sprintf("%.1f %s", n, unit)
		}
		n /= bytesPerKiB
	}
	return fmt.Sprintf("%.1f TB", n)
}

func formatCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return 0, nil
	}
	mult := map[byte]float64{
		'K': bytesPerKiB,
		'M': bytesPerKiB * bytesPerKiB,
		'G': bytesPerKiB * bytesPerKiB * bytesPerKiB,
		'B': 1,
	}
	last := s[len(s)-1]
	if m, ok := mult[last]; ok {
		v, err := strconv.ParseFloat(s[:len(s)-1], 64)
		if err != nil {
			return 0, err
		}
		return int64(v * m), nil
	}
	return strconv.ParseInt(s, 10, 64)
}

func compileGlob(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteByte('.')
		case '[':
			j := i + 1
			if j < len(pattern) && (pattern[j] == '!' || pattern[j] == '^') {
				j++
			}
			if j < len(pattern) && pattern[j] == ']' {
				j++
			}
			for j < len(pattern) && pattern[j] != ']' {
				j++
			}
			if j >= len(pattern) {
				b.WriteString(`\[`)
			} else {
				stuff := pattern[i+1 : j]
				stuff = strings.ReplaceAll(stuff, `\`, `\\`)
				if strings.HasPrefix(stuff, "!") {
					stuff = "^" + stuff[1:]
				}
				b.WriteByte('[')
				b.WriteString(stuff)
				b.WriteByte(']')
				i = j
			}
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

func fnmatch(pattern, text string) bool {
	re, err := compileGlob(pattern)
	if err != nil {
		return false
	}
	return re.MatchString(text)
}

type compiledIgnorePattern struct {
	dirOnly  bool
	base     string
	hasSlash bool
	re       *regexp.Regexp
}

func compileIgnorePatterns(patterns []string) []compiledIgnorePattern {
	compiled := make([]compiledIgnorePattern, 0, len(patterns))
	for _, pat := range patterns {
		if strings.HasSuffix(pat, "/") {
			base := strings.TrimRight(pat, "/")
			compiled = append(compiled, compiledIgnorePattern{
				dirOnly:  true,
				base:     base,
				hasSlash: strings.Contains(base, "/"),
			})
			continue
		}
		re, err := compileGlob(pat)
		if err != nil {
			continue
		}
		compiled = append(compiled, compiledIgnorePattern{
			hasSlash: strings.Contains(pat, "/"),
			re:       re,
		})
	}
	return compiled
}

func matchesCompiledIgnore(relPosix string, isDir bool, rules []compiledIgnorePattern) bool {
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	for _, rule := range rules {
		if rule.dirOnly {
			if !isDir {
				continue
			}
			if relClean == rule.base || strings.HasPrefix(relClean, rule.base+"/") {
				return true
			}
			if !rule.hasSlash && baseName == rule.base {
				return true
			}
		} else if rule.re != nil {
			if rule.re.MatchString(relClean) || (!rule.hasSlash && rule.re.MatchString(baseName)) {
				return true
			}
		}
	}
	return false
}

func parseExportIgnoreHeading(line string) (string, bool) {
	m := exportIgnoreHeadingRE.FindStringSubmatch(strings.TrimSpace(line))
	if len(m) != 2 {
		return "", false
	}
	return strings.ToUpper(m[1]), true
}

func parseExportIgnore(raw string) ExportIgnoreRules {
	var rules ExportIgnoreRules
	// Default unheaded rules to DETAILED.
	section := "DETAILED"
	for _, rawLine := range strings.Split(fsutil.NormalizeText(raw), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if heading, ok := parseExportIgnoreHeading(line); ok {
			section = heading
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimLeft(line, "/")
		if line == "" {
			continue
		}
		if section == "HIDDEN" {
			rules.Hidden = append(rules.Hidden, line)
		} else {
			rules.Detailed = append(rules.Detailed, line)
		}
	}
	return rules
}

func loadExportignore(root string) (ExportIgnoreRules, error) {
	ignorePath := filepath.Join(root, ".exportignore")
	data, err := os.ReadFile(ignorePath)
	if err != nil {
		if os.IsNotExist(err) {
			return ExportIgnoreRules{}, nil
		}
		return ExportIgnoreRules{}, fmt.Errorf("reading %s: %w", ignorePath, err)
	}
	return parseExportIgnore(string(data)), nil
}

// EnsureExportIgnoreSections adds missing .exportignore headings.
func EnsureExportIgnoreSections(content string) (string, bool) {
	normalized := fsutil.NormalizeText(content)
	hasDetailed, hasHidden := false, false
	for _, rawLine := range strings.Split(normalized, "\n") {
		if heading, ok := parseExportIgnoreHeading(rawLine); ok {
			if heading == "DETAILED" {
				hasDetailed = true
			} else if heading == "HIDDEN" {
				hasHidden = true
			}
		}
	}
	if hasDetailed && hasHidden {
		return normalized, false
	}

	trimmed := strings.TrimRight(normalized, "\n")
	if !hasDetailed {
		if trimmed == "" {
			trimmed = DetailedHeading
		} else {
			trimmed = DetailedHeading + "\n" + trimmed
		}
	}
	if !hasHidden {
		if trimmed == "" {
			trimmed = HiddenHeading
		} else {
			trimmed = trimmed + "\n\n" + HiddenHeading
		}
	}
	return trimmed + "\n", true
}

func matchesIgnore(relPosix string, isDir bool, patterns []string) bool {
	relClean := strings.TrimRight(relPosix, "/")
	baseName := filepath.Base(filepath.FromSlash(relClean))
	for _, pat := range patterns {
		if strings.HasSuffix(pat, "/") {
			if !isDir {
				continue
			}
			base := strings.TrimRight(pat, "/")
			if relClean == base || strings.HasPrefix(relClean, base+"/") {
				return true
			}
			if !strings.Contains(base, "/") && baseName == base {
				return true
			}
		} else if fnmatch(pat, relClean) {
			return true
		} else if !strings.Contains(pat, "/") && fnmatch(pat, baseName) {
			return true
		}
	}
	return false
}

func isCodeExcluded(relPosix string, isDir bool) bool {
	base := filepath.Base(filepath.FromSlash(strings.TrimRight(relPosix, "/")))
	low := strings.ToLower(base)
	if isDir {
		return fsutil.IsTestDir(low) || codeExcludedDirs[low]
	}
	if base == "AGENTS.md" || base == "CLAUDE.md" {
		return false
	}
	if strings.HasPrefix(low, "readme") ||
		strings.HasPrefix(low, "changelog") ||
		strings.HasPrefix(low, "license") ||
		strings.HasPrefix(low, "licence") {
		return true
	}
	return fsutil.IsTestFilename(base)
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isExportsDirName(name string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(name, "exports")
	}
	return name == "exports"
}

func isExcludedFile(path string) bool {
	name := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(name))
	return excludeNames[name] || excludeExt[ext] || fsutil.IsOSJunkFile(name)
}

func shouldIncludeFile(path string) bool {
	name := filepath.Base(path)
	if name == "AGENTS.md" || name == "CLAUDE.md" {
		return true
	}

	ext := filepath.Ext(name)
	extLower := strings.ToLower(ext)

	if excludeNames[name] || excludeExt[extLower] || fsutil.IsOSJunkFile(name) {
		return false
	}
	if includeNames[name] {
		return true
	}
	if strings.HasPrefix(name, ".env.") {
		return name == ".env.example"
	}
	if includeExt[ext] || includeExt[extLower] {
		return true
	}
	if ext == "" {
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		buf := make([]byte, 2)
		n, _ := f.Read(buf)
		return n == 2 && buf[0] == '#' && buf[1] == '!'
	}
	return false
}

func dirTotalSize(root string) int64 {
	var total int64
	stack := []string{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(cur, entry.Name())
			if entry.IsDir() {
				stack = append(stack, full)
			} else if entry.Type().IsRegular() {
				if info, err := entry.Info(); err == nil {
					total += info.Size()
				}
			}
		}
	}
	return total
}

func compileIncludeGlobs(patterns []string) []*regexp.Regexp {
	var compiled []*regexp.Regexp
	for _, pat := range patterns {
		normPat := strings.ReplaceAll(pat, `\`, "/")
		if re, err := compileGlob(normPat); err == nil {
			compiled = append(compiled, re)
		}
	}
	return compiled
}

func matchesCompiledInclude(relPosix string, compiled []*regexp.Regexp) bool {
	if len(compiled) == 0 {
		return true
	}
	for _, re := range compiled {
		if re.MatchString(relPosix) {
			return true
		}
	}
	return false
}

func scanProject(cfg scanConfig) ([]string, []sizedPath, []sizedPath) {
	var files []string
	var skipped []sizedPath
	var summaries []sizedPath

	hiddenRules := compileIgnorePatterns(cfg.exportignore.Hidden)
	detailedRules := compileIgnorePatterns(cfg.exportignore.Detailed)
	includeRules := compileIncludeGlobs(cfg.include)
	skipBase := filepath.Base(cfg.skipAbs)

	stack := []string{cfg.root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			full := filepath.Join(cur, name)
			rel, err := filepath.Rel(cfg.root, full)
			if err != nil {
				continue
			}
			relPosix := filepath.ToSlash(rel)

			if entry.IsDir() {
				if cfg.codeOnly && isCodeExcluded(relPosix, true) {
					continue
				}
				if matchesCompiledIgnore(relPosix, true, hiddenRules) {
					continue
				}
				if matchesCompiledIgnore(relPosix, true, detailedRules) {
					summaries = append(summaries, sizedPath{Path: full, Size: dirTotalSize(full)})
					continue
				}
				if name != ".github" {
					if summaryDirs[name] {
						summaries = append(summaries, sizedPath{Path: full, Size: dirTotalSize(full)})
						continue
					}
					if hiddenDirs[name] || strings.HasPrefix(name, ".") {
						continue
					}
				}
				stack = append(stack, full)
				continue
			}

			if !entry.Type().IsRegular() || (samePath(name, skipBase) && samePath(paths.ResolveAbs(full), cfg.skipAbs)) {
				continue
			}
			isMandatoryAgentDoc := name == "AGENTS.md" || name == "CLAUDE.md"
			if !isMandatoryAgentDoc {
				if cfg.codeOnly && isCodeExcluded(relPosix, false) {
					continue
				}
				if matchesCompiledIgnore(relPosix, false, hiddenRules) {
					continue
				}
			}
			if matchesCompiledIgnore(relPosix, false, detailedRules) {
				if info, err := entry.Info(); err == nil {
					skipped = append(skipped, sizedPath{Path: full, Size: info.Size()})
				}
				continue
			}
			if isExcludedFile(full) {
				if info, err := entry.Info(); err == nil {
					skipped = append(skipped, sizedPath{Path: full, Size: info.Size()})
				}
				continue
			}
			if matchesCompiledInclude(relPosix, includeRules) && shouldIncludeFile(full) {
				files = append(files, full)
			}
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i]) < strings.ToLower(files[j])
	})
	sort.Slice(skipped, func(i, j int) bool {
		return strings.ToLower(skipped[i].Path) < strings.ToLower(skipped[j].Path)
	})
	sort.Slice(summaries, func(i, j int) bool {
		return strings.ToLower(summaries[i].Path) < strings.ToLower(summaries[j].Path)
	})
	return files, skipped, summaries
}

func resolveOutputFromDir(root, exportDir string) string {
	val := strings.TrimSpace(exportDir)
	if val == "" {
		val = "exports"
	}
	if val == "." {
		return paths.ResolveAbs(filepath.Join(root, "project_export.md"))
	}
	val = paths.ExpandTilde(val)
	if filepath.IsAbs(val) {
		return paths.ResolveAbs(filepath.Join(val, "project_export.md"))
	}
	return paths.ResolveAbs(filepath.Join(root, val, "project_export.md"))
}

func isDangerousPath(p string) bool {
	clean := filepath.Clean(p)
	resolved := paths.ResolveAbs(p)
	if home, err := paths.HomeDir(); err == nil {
		homeClean := filepath.Clean(home)
		homeResolved := paths.ResolveAbs(home)
		if runtime.GOOS == "windows" {
			if strings.EqualFold(clean, homeClean) || strings.EqualFold(resolved, homeResolved) {
				return true
			}
		} else if clean == homeClean || resolved == homeResolved {
			return true
		}
	}
	if runtime.GOOS == "windows" {
		vol := filepath.VolumeName(clean)
		if clean == vol+`\` || clean == vol || clean == `\` {
			return true
		}
		return false
	}
	dangerous := map[string]bool{
		"/": true, "/home": true, "/usr": true, "/etc": true, "/var": true,
		"/boot": true, "/sys": true, "/proc": true, "/root": true,
	}
	if runtime.GOOS == "darwin" {
		dangerous["/Users"] = true
		dangerous["/System"] = true
		dangerous["/Applications"] = true
	}
	return dangerous[clean]
}

func dirFileStats(root string) (int, int64) {
	count := 0
	var totalBytes int64
	stack := []string{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(cur)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(cur, entry.Name())
			if entry.IsDir() {
				stack = append(stack, full)
			} else if entry.Type().IsRegular() {
				count++
				if info, err := entry.Info(); err == nil {
					totalBytes += info.Size()
				}
			}
		}
	}
	return count, totalBytes
}

func cleanExportsDir(root, targetDir string) int {
	targetResolved := paths.ResolveAbs(targetDir)
	rootResolved := paths.ResolveAbs(root)

	if isExportsDirName(filepath.Base(rootResolved)) {
		fmt.Fprintf(os.Stderr, "Refusing to bulk-delete: project root directory '%s' is named 'exports'.\n", rootResolved)
		return 1
	}
	if samePath(targetResolved, rootResolved) {
		fmt.Fprintln(os.Stderr, "Refusing to bulk-delete project root directory. Use 'make clean-export' to remove only project_export.md.")
		return 1
	}
	if !isExportsDirName(filepath.Base(targetResolved)) {
		fmt.Fprintf(os.Stderr, "Refusing to bulk-delete '%s': only directories named 'exports' can be bulk-cleaned.\n", targetResolved)
		return 1
	}
	if isDangerousPath(targetResolved) {
		fmt.Fprintf(os.Stderr, "Refusing to clean protected path: %s\n", targetResolved)
		return 1
	}
	info, err := os.Stat(targetResolved)
	if err != nil || !info.IsDir() {
		fmt.Printf("Nothing to clean (%s does not exist).\n", targetResolved)
		return 0
	}
	children, err := os.ReadDir(targetResolved)
	if err != nil || len(children) == 0 {
		fmt.Printf("Nothing to clean (%s is already empty).\n", targetResolved)
		return 0
	}

	fileCount, totalBytes := dirFileStats(targetResolved)
	topDirs := 0
	for _, c := range children {
		if c.IsDir() {
			topDirs++
		}
	}
	detail := fmt.Sprintf("%d file(s)", fileCount)
	if topDirs > 0 && fileCount == 0 {
		detail = fmt.Sprintf("%d empty folder(s)", topDirs)
	}

	fmt.Printf("About to delete %s (%s) inside: %s/\n", detail, humanSize(float64(totalBytes)), targetResolved)
	if !ui.ConfirmYes(os.Stdout, "Continue? [y/N] ") {
		fmt.Println("Cancelled.")
		return 0
	}

	for _, item := range children {
		itemPath := filepath.Join(targetResolved, item.Name())
		if err := os.RemoveAll(itemPath); err != nil {
			fmt.Fprintf(os.Stderr, "Error removing %s: %v\n", itemPath, err)
			return 1
		}
	}
	fmt.Printf("Cleaned %s (%s) from %s/.\n", detail, humanSize(float64(totalBytes)), targetResolved)
	return 0
}

func langFor(path string) string {
	name := filepath.Base(path)
	switch name {
	case "Dockerfile", "Containerfile":
		return "dockerfile"
	case "Makefile", "makefile", "GNUmakefile", "Justfile", "justfile":
		return "makefile"
	case ".env.example", ".env.sample", ".env.template", ".gitignore", ".dockerignore",
		".editorconfig", ".nvmrc", ".python-version", ".ruby-version", ".node-version", ".tool-versions":
		return "bash"
	case "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml":
		return "yaml"
	}
	ext := filepath.Ext(name)
	if v, ok := langMap[ext]; ok {
		return v
	}
	return langMap[strings.ToLower(ext)]
}

func decodeText(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	// Fallback to Latin-1 byte mapping.
	runes := make([]rune, len(raw))
	for i, b := range raw {
		runes[i] = rune(b)
	}
	return string(runes)
}

type tokenEstimate struct {
	ChatGPT int64
	Claude  int64
	Gemini  int64
}

func isEmojiModifier(r rune) bool {
	return r == emojiZWJ ||
		(r >= emojiVSMin && r <= emojiVSMax) ||
		(r >= emojiSkinMin && r <= emojiSkinMax)
}

func classifyWordRune(s string, idx int) (ok bool, size int, isUnderscore, isUpper, isLatinExt, isOtherScript bool) {
	b := s[idx]
	if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
		return true, 1, false, b >= 'A' && b <= 'Z', false, false
	}
	if b == '_' {
		return true, 1, true, false, false, false
	}
	if b >= 0x80 {
		r, sz := utf8.DecodeRuneInString(s[idx:])
		if sz <= 0 {
			sz = 1
		}
		if unicode.IsLetter(r) {
			if r <= maxLatinExtRune {
				return true, sz, false, unicode.IsUpper(r), true, false
			}
			return true, sz, false, unicode.IsUpper(r), false, true
		}
	}
	return false, 0, false, false, false, false
}

func segmentCost(in segmentInput) (dg, dm, dc float64) {
	if in.length == 0 {
		return 0, 0, 0
	}
	latinLen := in.length - in.otherScript
	if latinLen > 0 {
		base := 1.0
		if !in.isFirst {
			base = nonFirstSegBase
		}
		if latinLen > gptSubwordBaseLen {
			base += float64(latinLen-gptSubwordBaseLen) / gptSubwordCharStep
		}
		dg += base + float64(in.latinExt)*latinExtGPTWeight
		if in.isFirst {
			dm += base*1.04 + float64(in.latinExt)*latinExtGeminiWeight
			dc += base*1.12 + float64(in.latinExt)*latinExtClaudeWeight
		} else if in.isAfterCamel {
			dm += (base+0.07)*1.04 + float64(in.latinExt)*latinExtGeminiWeight
			dc += (base+0.25)*1.10 + float64(in.latinExt)*latinExtClaudeWeight
		} else {
			dm += base*1.05 + float64(in.latinExt)*latinExtGeminiWeight
			dc += (base+0.12)*1.12 + float64(in.latinExt)*latinExtClaudeWeight
		}
	}
	if in.otherScript > 0 {
		dg += float64(in.otherScript) * otherScriptGPTCost
		dm += float64(in.otherScript) * otherScriptGemCost
		dc += float64(in.otherScript) * otherScriptClaude
	}
	return dg, dm, dc
}

func scanWhitespaceCost(text string, idx int) (nextIdx int, dg, dm, dc float64) {
	n := len(text)
	firstByte := text[idx]
	start := idx
	newlines := 0
	for idx < n && (text[idx] == ' ' || text[idx] == '\t' || text[idx] == '\n' || text[idx] == '\r') {
		if text[idx] == '\n' {
			newlines++
		}
		idx++
	}
	wsLen := idx - start
	if newlines == 0 && wsLen == 1 && firstByte == ' ' {
		if idx >= n {
			return idx, 1.0, 1.0, 1.0
		}
		if ok, _, isUnder, _, _, _ := classifyWordRune(text, idx); ok && !isUnder {
			return idx, 0, 0, 0
		}
		if text[idx] >= '0' && text[idx] <= '9' {
			return idx, 1.0, 1.0, 1.0
		}
		return idx, 0.25, 0.55, 0.85
	}
	extraWS := wsLen - newlines
	dg = float64(newlines/2)*1.0 + float64(newlines%2)*0.35 + float64(extraWS)/4.0
	dm = float64(newlines)*1.0 + float64(extraWS)/2.4
	dc = float64(newlines)*1.0 + float64(extraWS)/2.4
	return idx, dg, dm, dc
}

func scanIdentifierCost(text string, idx int) (nextIdx int, dg, dm, dc float64) {
	ok, sz, isFirstUnder, isFirstUpper, isFirstLatinExt, isFirstOther := classifyWordRune(text, idx)
	if !ok {
		return idx, 0, 0, 0
	}
	segLen, segLatinExt, segOther, letterSegs, underscores := 0, 0, 0, 0, 0
	isAfterCamel, isPrevLower := false, false

	if isFirstUnder {
		underscores++
	} else {
		segLen = 1
		if isFirstLatinExt {
			segLatinExt = 1
		}
		if isFirstOther {
			segOther = 1
		}
		isPrevLower = !isFirstUpper
	}
	idx += sz

	n := len(text)
	for idx < n {
		okNext, nextSz, isNextUnder, isNextUpper, isNextLatinExt, isNextOther := classifyWordRune(text, idx)
		if !okNext {
			break
		}
		if isNextUnder {
			if segLen > 0 {
				g, m, c := segmentCost(segmentInput{length: segLen, latinExt: segLatinExt, otherScript: segOther, isFirst: letterSegs == 0, isAfterCamel: isAfterCamel})
				dg, dm, dc = dg+g, dm+m, dc+c
				letterSegs++
				segLen, segLatinExt, segOther = 0, 0, 0
				isAfterCamel = false
			}
			underscores++
			dg, dm, dc = dg+0.35, dm+0.70, dc+0.90
			isPrevLower = false
			idx += nextSz
			continue
		}
		if isPrevLower && isNextUpper && segLen > 0 {
			g, m, c := segmentCost(segmentInput{length: segLen, latinExt: segLatinExt, otherScript: segOther, isFirst: letterSegs == 0, isAfterCamel: isAfterCamel})
			dg, dm, dc = dg+g, dm+m, dc+c
			letterSegs++
			segLen, segLatinExt, segOther = 0, 0, 0
			isAfterCamel = true
		}
		segLen++
		if isNextLatinExt {
			segLatinExt++
		}
		if isNextOther {
			segOther++
		}
		isPrevLower = !isNextUpper
		idx += nextSz
	}

	if segLen > 0 {
		g, m, c := segmentCost(segmentInput{length: segLen, latinExt: segLatinExt, otherScript: segOther, isFirst: letterSegs == 0, isAfterCamel: isAfterCamel})
		dg, dm, dc = dg+g, dm+m, dc+c
		letterSegs++
	}
	if letterSegs == 0 && underscores > 0 {
		dg += float64(underscores) * 0.90
		dm += float64(underscores) * 0.95
		dc += float64(underscores) * 1.00
	} else if isFirstUnder && letterSegs > 0 {
		dg, dm, dc = dg+0.45, dm+0.75, dc+0.90
	}
	return idx, dg, dm, dc
}

func scanSymbolCost(text string, idx int) (nextIdx int, dg, dm, dc float64) {
	r, size := utf8.DecodeRuneInString(text[idx:])
	if size <= 0 {
		size = 1
	}
	idx += size
	if isEmojiModifier(r) {
		return idx, 0.5, 0.5, 0.5
	}
	if r <= maxLatinExtRune {
		return idx, 1.0, 1.0, 1.15
	}
	dg, dm, dc = 1.5, 1.4, 1.8
	n := len(text)
	for idx < n {
		nr, nsz := utf8.DecodeRuneInString(text[idx:])
		if nsz <= 0 || !isEmojiModifier(nr) {
			break
		}
		idx += nsz
		dg, dm, dc = dg+0.5, dm+0.5, dc+0.5
		if nr == emojiZWJ && idx < n {
			jr, jsz := utf8.DecodeRuneInString(text[idx:])
			if jsz > 0 && jr >= 0x80 && !unicode.IsSpace(jr) {
				idx += jsz
				dg, dm, dc = dg+0.5, dm+0.5, dc+0.5
			}
		}
	}
	return idx, dg, dm, dc
}

func estimateTokens(text string) tokenEstimate {
	if len(text) == 0 {
		return tokenEstimate{}
	}

	var gpt, claude, gemini float64
	n := len(text)
	for i := 0; i < n; {
		b := text[i]
		if b == '\n' || b == '\r' || b == ' ' || b == '\t' {
			var dg, dm, dc float64
			i, dg, dm, dc = scanWhitespaceCost(text, i)
			gpt, gemini, claude = gpt+dg, gemini+dm, claude+dc
			continue
		}
		// Digits: OpenAI=3/token, Gemini/Claude=1/token.
		if b >= '0' && b <= '9' {
			start := i
			for i < n && text[i] >= '0' && text[i] <= '9' {
				i++
			}
			dLen := i - start
			gpt += float64((dLen + gptSingleDigitGap) / gptDigitChunkSize)
			gemini += float64(dLen)
			claude += float64(dLen)
			continue
		}
		if ok, _, _, _, _, _ := classifyWordRune(text, i); ok {
			var dg, dm, dc float64
			i, dg, dm, dc = scanIdentifierCost(text, i)
			gpt, gemini, claude = gpt+dg, gemini+dm, claude+dc
			continue
		}
		if b >= 0x80 {
			var dg, dm, dc float64
			i, dg, dm, dc = scanSymbolCost(text, i)
			gpt, gemini, claude = gpt+dg, gemini+dm, claude+dc
			continue
		}

		start := i
		for i < n {
			ch := text[i]
			if ch >= 0x80 || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' ||
				(ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
				break
			}
			i++
		}
		pLen := i - start
		if pLen == 1 {
			gpt, gemini, claude = gpt+0.85, gemini+0.95, claude+1.05
		} else {
			gpt += 0.45 + float64(pLen)*0.35
			gemini += 0.60 + float64(pLen)*0.55
			claude += 0.75 + float64(pLen)*0.85
		}
	}

	return tokenEstimate{
		ChatGPT: int64(gpt + 0.5),
		Claude:  int64(claude + 0.5),
		Gemini:  int64(gemini + 0.5),
	}
}

func relativeSlashPath(root, fullPath string) string {
	rel, err := filepath.Rel(root, fullPath)
	if err != nil {
		return filepath.ToSlash(fullPath)
	}
	return filepath.ToSlash(rel)
}

func collectValidFiles(root string, files []string, maxSize int64) ([]validFile, []sizedPath) {
	var valid []validFile
	var oversized []sizedPath
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		rel := relativeSlashPath(root, f)
		if info.Size() > maxSize {
			oversized = append(oversized, sizedPath{Path: f, Size: info.Size()})
			fmt.Printf("  skipped (size): %s\n", rel)
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Printf("  skipped (read): %s\n", rel)
			continue
		}
		valid = append(valid, validFile{Path: f, Content: decodeText(raw)})
	}
	return valid, oversized
}

func renderExportMarkdown(in exportRenderInput) ([]byte, int64) {
	var out bytes.Buffer
	fmt.Fprintf(&out, "# Project Export — %s\n\n", filepath.Base(in.root))
	fmt.Fprintf(&out, "**Root:** `%s`\n\n", in.root)
	fmt.Fprintf(&out, "**Files:** %d\n\n", in.totalFiles)
	out.WriteString("---\n\n## Contents\n\n")

	for _, vf := range in.valid {
		fmt.Fprintf(&out, "- `%s`\n", relativeSlashPath(in.root, vf.Path))
	}
	for _, sp := range in.skipped {
		fmt.Fprintf(&out, "- `%s` (%s, content omitted)\n", relativeSlashPath(in.root, sp.Path), humanSize(float64(sp.Size)))
	}
	for _, sm := range in.summaries {
		fmt.Fprintf(&out, "- `%s/` (%s, content omitted)\n", relativeSlashPath(in.root, sm.Path), humanSize(float64(sm.Size)))
	}
	out.WriteString("\n---\n\n")

	var totalBytes int64
	for _, vf := range in.valid {
		size := int64(len(vf.Content))
		totalBytes += size
		fmt.Fprintf(&out, "## `%s`\n\n", relativeSlashPath(in.root, vf.Path))
		fmt.Fprintf(&out, "Size: %s bytes\n\n", formatCommas(size))
		if strings.TrimSpace(vf.Content) == "" {
			out.WriteString("_(empty file)_\n\n")
		}
		fence := "```"
		for strings.Contains(vf.Content, fence) {
			fence += "`"
		}
		fmt.Fprintf(&out, "%s%s\n", fence, langFor(vf.Path))
		out.WriteString(vf.Content)
		if !strings.HasSuffix(vf.Content, "\n") {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "%s\n\n---\n\n", fence)
	}

	for _, sp := range in.skipped {
		fmt.Fprintf(&out, "## `%s`\n\n", relativeSlashPath(in.root, sp.Path))
		fmt.Fprintf(&out, "Size: %s bytes\n\n", formatCommas(sp.Size))
		out.WriteString("_(Content was not included by reta export)_\n\n---\n\n")
	}
	for _, sm := range in.summaries {
		fmt.Fprintf(&out, "## `%s/`\n\n", relativeSlashPath(in.root, sm.Path))
		fmt.Fprintf(&out, "Size: %s bytes\n\n", formatCommas(sm.Size))
		out.WriteString("_(Directory content was not included by reta export)_\n\n---\n\n")
	}
	return out.Bytes(), totalBytes
}

// Run exports project files.
func Run(args []string) error {
	parser := cli.NewParser()
	var showHelp bool
	var shouldClean bool
	var shouldCleanExports bool
	var isCodeOnly bool
	rootArg := "."
	dirArg := "exports"
	outputArg := ""
	maxSizeStr := defaultMaxFileSize
	var includeArgs []string
	warnMBStr := defaultWarnMB

	parser.Bool(&showHelp, "help", "h")
	parser.Bool(&shouldClean, "clean", "")
	parser.Bool(&shouldCleanExports, "clean-exports", "")
	parser.Bool(&isCodeOnly, "code", "")
	parser.String(&rootArg, "root", "r")
	parser.String(&dirArg, "dir", "d")
	parser.String(&outputArg, "output", "o")
	parser.String(&maxSizeStr, "max-size", "")
	parser.StringSlice(&includeArgs, "include", "")
	parser.String(&warnMBStr, "warn-mb", "")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if len(pos) > 0 {
		return cli.Exit(2, "unexpected argument: %s", pos[0])
	}

	warnMB, err := strconv.ParseFloat(warnMBStr, 64)
	if err != nil {
		return cli.Exit(2, "invalid --warn-mb value: %s", warnMBStr)
	}

	root := paths.ResolveAbs(rootArg)
	output := resolveOutputFromDir(root, dirArg)
	if outputArg != "" {
		output = paths.ResolveAbs(outputArg)
	}
	maxSize, err := parseSize(maxSizeStr)
	if err != nil {
		return cli.Exit(2, "invalid --max-size '%s': %v", maxSizeStr, err)
	}

	if isDangerousPath(root) {
		fmt.Printf("Refusing to scan protected path: %s\n", root)
		return cli.Exit(1, "")
	}
	if _, err := os.Stat(root); err != nil {
		fmt.Printf("Root not found: %s\n", root)
		return cli.Exit(1, "")
	}
	if err := retasign.RequireSignatureForPath(root); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	if shouldCleanExports {
		if code := cleanExportsDir(root, filepath.Dir(output)); code != 0 {
			return cli.Exit(code, "")
		}
		return nil
	}

	if shouldClean {
		if info, statErr := os.Stat(output); statErr == nil && info.Mode().IsRegular() {
			if rmErr := os.Remove(output); rmErr != nil {
				return cli.Wrap(1, rmErr, "removing %s", output)
			}
			fmt.Printf("Removed old export: %s\n", output)
		}
	}

	exportignore, err := loadExportignore(root)
	if err != nil {
		return cli.Wrap(1, err, "")
	}
	fmt.Printf("Scanning: %s\n", root)
	fmt.Printf("Output:   %s\n", output)
	fmt.Printf("Max size: %s\n", humanSize(float64(maxSize)))
	ruleCount := len(exportignore.Detailed) + len(exportignore.Hidden)
	if ruleCount > 0 {
		fmt.Printf("Ignore:   %d rules from .exportignore (%d detailed, %d hidden)\n",
			ruleCount, len(exportignore.Detailed), len(exportignore.Hidden))
	}
	fmt.Println()

	files, skipped, summaries := scanProject(scanConfig{
		root:         root,
		include:      includeArgs,
		exportignore: exportignore,
		skipAbs:      output,
		codeOnly:     isCodeOnly,
	})
	if len(files) == 0 {
		fmt.Println("No matching files.")
		return cli.Exit(1, "")
	}

	fmt.Printf("Found %d files (%d skipped, %d dirs summarized). Writing...\n\n", len(files), len(skipped), len(summaries))
	valid, oversized := collectValidFiles(root, files, maxSize)
	skipped = append(skipped, oversized...)
	sort.Slice(skipped, func(i, j int) bool {
		return strings.ToLower(skipped[i].Path) < strings.ToLower(skipped[j].Path)
	})

	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return cli.Wrap(1, err, "creating output dir")
	}

	rendered, totalBytes := renderExportMarkdown(exportRenderInput{
		root:       root,
		totalFiles: len(files),
		valid:      valid,
		skipped:    skipped,
		summaries:  summaries,
	})
	if err := os.WriteFile(output, rendered, 0o644); err != nil {
		return cli.Wrap(1, err, "writing %s", output)
	}

	sizeMB := float64(totalBytes) / (bytesPerKiB * bytesPerKiB)
	est := estimateTokens(string(rendered))
	fmt.Println("\nDone.")
	fmt.Printf("Files:  %d included, %d skipped, %d dirs summarized, Total: %s\n",
		len(valid), len(skipped), len(summaries), humanSize(float64(totalBytes)))
	fmt.Printf("Tokens: ~%s ChatGPT (o200k) | ~%s Gemini | ~%s Claude 4.7+ (est.)\n",
		formatCommas(est.ChatGPT), formatCommas(est.Gemini), formatCommas(est.Claude))
	fmt.Printf("Output: %s\n", output)

	if sizeMB > warnMB {
		fmt.Printf("\nWarning: %.2f MB exceeds %.1f MB threshold.\n", sizeMB, warnMB)
		fmt.Println("Add .exportignore rules or narrow with --include.")
	}
	return nil
}
