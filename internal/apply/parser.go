package apply

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/fsutil"
)

const (
	minFenceLength       = 3
	maxCommentProbeLines = 3
	minPathExtLength     = 2
	maxPathExtLength     = 12

	segKindText          = "text"
	segKindFence         = "fence"
	segKindSearchReplace = "search_replace"

	labelFind         = "find"
	labelReplace      = "replace"
	labelReplaceAll   = "replace_all"
	labelDelete       = "delete"
	labelInsertBefore = "insert_before"
	labelInsertAfter  = "insert_after"
	labelWriteFile    = "write_file"

	langDiff          = "diff"
	langPlaintext     = "plaintext"
	fileCommentPrefix = "file:"
	diffOldFilePrefix = "--- "
	diffNewFilePrefix = "+++ "
	diffStripPrefix   = "b/"
	diffDevNull       = "/dev/null"
	diffHunkPrefix    = "@@"
	diffNoNewlineMeta = `\ No newline at end of file`
)

var (
	headingFileRE     = regexp.MustCompile(`^#{1,6}\s+(?:\d+[.)]\s+|[-*•]\s+)?(?:\*\*|__)?(?:(?:New\s+File|Create\s+File|Full\s+File|Yeni\s+Dosya|Tam\s+Dosya|File|Path|Dosya)\s*:\s*)?(?:\*\*|__)?` + "`?" + `((?:[A-Za-z0-9_.\-/\\]*\.[A-Za-z0-9_]+|(?:[A-Za-z0-9_.\-/\\]*[/\\])?(?:Makefile|Dockerfile|Containerfile|Justfile|Taskfile\.ya?ml)))` + "`?")
	inlineFileRE      = regexp.MustCompile(`^(?:\d+[.)]\s+|[-*•]\s+)?(?:\*\*|__)?(?:(?:New\s+File|Create\s+File|Full\s+File|Yeni\s+Dosya|Tam\s+Dosya|File|Path|Target|Update|Modify|Create|Edit|Dosya)(?:\*\*|__)?(?:\s*:\s*|\s+))?(?:\*\*|__)?\s*` + "`" + `((?:[A-Za-z0-9_.\-/\\]*\.[A-Za-z0-9_]+|(?:[A-Za-z0-9_.\-/\\]*[/\\])?(?:Makefile|Dockerfile|Containerfile)))` + "`" + `(?:\*\*|__)?(?:\s*\([^)]*\))?\s*:?\s*$`)
	plainLabelPath    = regexp.MustCompile(`^(?:\d+[.)]\s+|[-*•]\s+)?(?:\*\*|__)?(?:New\s+File|Create\s+File|Full\s+File|Yeni\s+Dosya|Tam\s+Dosya|File|Path|Dosya)(?:\*\*|__)?\s*:\s*(?:\*\*|__)?` + "`?" + `([A-Za-z0-9_.\-/\\]+)` + "`?" + `(?:\*\*|__)?(?:\s*\([^)]*\))?\s*:?\s*$`)
	writeFileIntentRE = regexp.MustCompile(`(?i)(?:\b(?:new\s+file|create\s+file|full\s+file|yeni\s+dosya|tam\s+dosya)\b|^(?:#{1,6}\s+)?(?:\d+[.)]\s+|[-*•]\s+)?(?:\*\*|__)?create(?:\*\*|__)?(?:\s*:|\s+)|\(\s*(?:new|create|full)\s*\))`)
	deleteFileRE      = regexp.MustCompile(`(?i)^(?:delete|remove|rm)\s+(?:file\s+)?` + "`?" + `([A-Za-z0-9_.\-/\\]*\.[A-Za-z0-9_]+)` + "`?" + `\s*$`)
	scopeMentionRE    = regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_]*(?:\\.[A-Za-z_][A-Za-z0-9_]*)?)`")

	searchMarkerRE = regexp.MustCompile(`^<{5,9}\s*SEARCH\s*$`)
	divideMarkerRE = regexp.MustCompile(`^={5,9}\s*$`)
	replaceEndRE   = regexp.MustCompile(`^>{5,9}\s*REPLACE\s*$`)

	elisionPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?m)^\s*(?://|#|--|/\*|\*)\s*\.{3}\s*(?:existing|rest|unchanged|remaining|more|omit|skipped|previous|other)\b`),
		regexp.MustCompile(`(?m)^\s*(?://|#|--)\s*\.\.\.\s*$`),
		regexp.MustCompile(`(?m)^\s*\.\.\.\s*(?:existing|rest|unchanged|mevcut|devamı)\b`),
	}
)

var extLanguageMap = map[string]string{
	".py": "python", ".pyi": "python",
	".js": "javascript", ".jsx": "jsx", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".tsx": "tsx",
	".go": "go", ".rs": "rust", ".java": "java", ".kt": "kotlin", ".kts": "kotlin",
	".rb": "ruby", ".php": "php", ".cs": "csharp", ".swift": "swift",
	".c": "c", ".h": "c", ".cpp": "cpp", ".hpp": "cpp", ".cc": "cpp",
	".sh": "bash", ".bash": "bash", ".zsh": "bash", ".ps1": "powershell",
	".html": "html", ".htm": "html", ".css": "css", ".scss": "scss",
	".json": "json", ".yml": "yaml", ".yaml": "yaml", ".toml": "toml",
	".sql": "sql", ".md": "markdown", ".xml": "xml", ".mk": "makefile",
}

type fencedBlock struct {
	Lang     string
	FileHint string
	Body     string
	StartLn  int
}

type rawSegment struct {
	Kind      string
	Text      string
	Fence     fencedBlock
	SRFind    string
	SRReplace string
}

var fenceLangAliases = map[string]string{
	"py": "python", "js": "javascript", "ts": "typescript",
	"sh": "bash", "zsh": "bash", "shell": "bash",
	"yml": "yaml", "md": "markdown", "txt": "text", "plaintext": "text",
	"c++": "cpp", "c#": "csharp", "rs": "rust", "rb": "ruby",
	"kt": "kotlin", "ps1": "powershell", "docker": "dockerfile", "mk": "makefile",
}

var nonCodeFenceLangs = map[string]bool{
	"bash": true, "powershell": true, "console": true, "terminal": true,
	"cmd": true, "bat": true, "dos": true, "text": true,
	"output": true, "log": true, "markdown": true, "mermaid": true,
}

type markdownParser struct {
	ops               []ParsedOp
	currentFile       string
	pendingLabel      string
	pendingScope      string
	pendingKind       OpKind
	pendingFind       string
	pendingFile       string
	pendingLang       string
	hasPendingFind    bool
	pendingExplicit   bool
	proseAfterFind    bool
	proseAfterEmitted bool
	emittedFiles      map[string]bool
}

// DetectLanguage infers syntax highlighting language.
func DetectLanguage(filePath, fenceLang string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	if lang, ok := extLanguageMap[ext]; ok {
		return lang
	}
	switch filepath.Base(filePath) {
	case "Makefile", "GNUmakefile", "makefile":
		return "makefile"
	case "Dockerfile", "Containerfile":
		return "dockerfile"
	}
	clean := strings.ToLower(strings.TrimSpace(fenceLang))
	if clean != "" {
		return clean
	}
	return langPlaintext
}

// HasElision detects AI truncation placeholders.
func HasElision(code string) bool {
	for _, pattern := range elisionPatterns {
		if pattern.MatchString(code) {
			return true
		}
	}
	return false
}

// ParseMarkdown extracts edits from markdown.
func ParseMarkdown(markdown string) []ParsedOp {
	segments := tokenizeSegments(markdown)
	parser := &markdownParser{}
	for _, seg := range segments {
		parser.processSegment(seg)
	}
	parser.flushPendingFind()
	return parser.ops
}

func (p *markdownParser) processSegment(seg rawSegment) {
	switch seg.Kind {
	case segKindText:
		p.processText(seg.Text)
	case segKindSearchReplace:
		p.processSearchReplace(seg)
	case segKindFence:
		p.processFence(seg.Fence)
	}
}

func (p *markdownParser) recordOp(op ParsedOp) {
	p.ops = append(p.ops, op)
	if p.emittedFiles == nil {
		p.emittedFiles = make(map[string]bool)
	}
	if op.FilePath != "" {
		p.emittedFiles[op.FilePath] = true
	}
	p.proseAfterEmitted = false
}

func (p *markdownParser) processText(text string) {
	for _, rawLine := range strings.Split(text, "\n") {
		if filePath, isWriteHint := extractFilePathFromLine(rawLine); filePath != "" {
			if filePath != p.currentFile {
				p.flushPendingFind()
				p.currentFile = filePath
				if p.pendingLabel != labelWriteFile {
					p.pendingLabel = ""
				}
				p.pendingScope = ""
			}
			if isWriteHint {
				p.pendingLabel = labelWriteFile
			}
			p.proseAfterFind = false
			p.proseAfterEmitted = false
			continue
		}
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if match := deleteFileRE.FindStringSubmatch(trimmed); len(match) == 2 {
			p.flushPendingFind()
			fp := cleanCandidatePath(match[1])
			p.recordOp(ParsedOp{
				Index:    len(p.ops) + 1,
				FilePath: fp,
				Language: DetectLanguage(fp, ""),
				Kind:     OpDeleteFile,
			})
			continue
		}
		if label := classifyLabel(rawLine); label != "" {
			p.pendingLabel = label
			p.proseAfterFind = false
			p.proseAfterEmitted = false
			continue
		}
		if isSectionResetLine(trimmed) {
			p.flushPendingFind()
			p.currentFile = ""
			p.pendingLabel = ""
			p.pendingScope = ""
			p.proseAfterFind = false
			p.proseAfterEmitted = false
			continue
		}
		if match := scopeMentionRE.FindStringSubmatch(rawLine); len(match) == 2 && !looksLikePath(match[1]) {
			p.pendingScope = match[1]
		}
		if p.hasPendingFind {
			p.proseAfterFind = true
		}
		if p.currentFile != "" && p.emittedFiles[p.currentFile] {
			p.proseAfterEmitted = true
		}
	}
}

func (p *markdownParser) processSearchReplace(seg rawSegment) {
	p.flushPendingFind()
	filePath := seg.Fence.FileHint
	if filePath == "" {
		filePath = p.currentFile
	}
	p.recordOp(ParsedOp{
		Index:      len(p.ops) + 1,
		FilePath:   filePath,
		Language:   DetectLanguage(filePath, seg.Fence.Lang),
		Kind:       OpReplace,
		Find:       seg.SRFind,
		Replace:    seg.SRReplace,
		ScopeHint:  p.pendingScope,
		HasElision: HasElision(seg.SRFind) || HasElision(seg.SRReplace),
	})
	p.pendingLabel = ""
	p.pendingScope = ""
}

func (p *markdownParser) processFence(fence fencedBlock) {
	filePath, hasExplicitTarget := p.resolveFenceFilePath(fence)
	if strings.EqualFold(fence.Lang, langDiff) {
		p.flushPendingFind()
		diffOps := parseUnifiedDiff(fence.Body, filePath, len(p.ops)+1)
		for _, op := range diffOps {
			p.recordOp(op)
		}
		p.pendingLabel = ""
		p.pendingScope = ""
		return
	}

	switch p.pendingLabel {
	case labelFind, labelReplaceAll, labelInsertBefore, labelInsertAfter:
		p.setPendingFind(fence, filePath, kindForLabel(p.pendingLabel), true)
		p.pendingLabel = ""
	case labelReplace:
		p.applyReplaceLabel(fence, filePath)
	case labelDelete:
		p.flushPendingFind()
		p.recordOp(ParsedOp{
			Index:     len(p.ops) + 1,
			FilePath:  filePath,
			Language:  DetectLanguage(filePath, fence.Lang),
			Kind:      OpDelete,
			Find:      fence.Body,
			ScopeHint: p.pendingScope,
		})
		p.pendingLabel = ""
		p.pendingScope = ""
	case labelWriteFile:
		p.flushPendingFind()
		p.recordOp(ParsedOp{
			Index:      len(p.ops) + 1,
			FilePath:   filePath,
			Language:   DetectLanguage(filePath, fence.Lang),
			Kind:       OpWriteFile,
			Replace:    fence.Body,
			HasElision: HasElision(fence.Body),
		})
		p.pendingLabel = ""
		p.pendingScope = ""
	default:
		if !hasExplicitTarget {
			if filePath == "" && (len(p.ops) > 0 || p.hasPendingFind) {
				return
			}
			if filePath != "" && isNonTargetFenceForFile(filePath, fence.Lang) {
				return
			}
			if !p.hasPendingFind && filePath != "" && fence.Lang == "" && p.emittedFiles[filePath] && p.proseAfterEmitted {
				return
			}
		}
		p.handleUnlabeledFence(fence, filePath)
	}
}

func (p *markdownParser) resolveFenceFilePath(fence fencedBlock) (string, bool) {
	filePath := fence.FileHint
	if filePath == "" {
		filePath = extractFileFromCommentLine(fence.Body)
	}
	if filePath == "" {
		return p.currentFile, false
	}
	if filePath != p.currentFile {
		p.flushPendingFind()
		p.currentFile = filePath
		p.proseAfterEmitted = false
	}
	return filePath, true
}

func (p *markdownParser) setPendingFind(fence fencedBlock, filePath string, kind OpKind, isExplicit bool) {
	p.flushPendingFind()
	p.hasPendingFind = true
	p.pendingExplicit = isExplicit
	p.proseAfterFind = false
	p.pendingKind = kind
	p.pendingFind = fence.Body
	p.pendingFile = filePath
	p.pendingLang = fence.Lang
}

func (p *markdownParser) applyReplaceLabel(fence fencedBlock, filePath string) {
	if !p.hasPendingFind {
		p.recordOp(ParsedOp{
			Index:      len(p.ops) + 1,
			FilePath:   filePath,
			Language:   DetectLanguage(filePath, fence.Lang),
			Kind:       OpWriteFile,
			Replace:    fence.Body,
			HasElision: HasElision(fence.Body),
			Warnings:   []string{"Replace block had no preceding Find block; treated as full-file write."},
		})
		p.pendingLabel = ""
		return
	}
	kind := p.pendingKind
	if kind == "" {
		kind = OpReplace
	}
	if strings.TrimSpace(fence.Body) == "" && kind == OpReplace {
		kind = OpDelete
	}
	p.recordOp(ParsedOp{
		Index:      len(p.ops) + 1,
		FilePath:   p.pendingFile,
		Language:   DetectLanguage(p.pendingFile, p.pendingLang),
		Kind:       kind,
		Find:       p.pendingFind,
		Replace:    fence.Body,
		ScopeHint:  p.pendingScope,
		HasElision: HasElision(p.pendingFind) || HasElision(fence.Body),
	})
	p.clearPendingFind()
	p.pendingLabel = ""
	p.pendingScope = ""
}

func (p *markdownParser) handleUnlabeledFence(fence fencedBlock, filePath string) {
	if !p.hasPendingFind {
		p.setPendingFind(fence, filePath, OpReplace, false)
		return
	}
	if filePath != p.pendingFile {
		p.setPendingFind(fence, filePath, OpReplace, false)
		return
	}
	if !p.pendingExplicit && shouldRejectUnlabeledPair(p.pendingLang, fence.Lang, p.proseAfterFind) {
		p.flushPendingFind()
		return
	}
	p.recordOp(ParsedOp{
		Index:      len(p.ops) + 1,
		FilePath:   p.pendingFile,
		Language:   DetectLanguage(p.pendingFile, p.pendingLang),
		Kind:       OpReplace,
		Find:       p.pendingFind,
		Replace:    fence.Body,
		ScopeHint:  p.pendingScope,
		HasElision: HasElision(p.pendingFind) || HasElision(fence.Body),
		IsInferred: true,
		Warnings:   []string{"Unlabeled consecutive code blocks inferred as Find -> Replace pair."},
	})
	p.clearPendingFind()
	p.pendingScope = ""
}

func (p *markdownParser) flushPendingFind() {
	if !p.hasPendingFind {
		return
	}
	if p.pendingExplicit {
		if p.pendingKind == OpDelete {
			p.recordOp(ParsedOp{
				Index:     len(p.ops) + 1,
				FilePath:  p.pendingFile,
				Language:  DetectLanguage(p.pendingFile, p.pendingLang),
				Kind:      OpDelete,
				Find:      p.pendingFind,
				ScopeHint: p.pendingScope,
			})
		} else {
			p.recordOp(ParsedOp{
				Index:      len(p.ops) + 1,
				FilePath:   p.pendingFile,
				Language:   DetectLanguage(p.pendingFile, p.pendingLang),
				Kind:       p.pendingKind,
				Find:       p.pendingFind,
				ScopeHint:  p.pendingScope,
				HasElision: HasElision(p.pendingFind),
				ParseError: "Find block had no matching Replace block.",
			})
		}
		p.clearPendingFind()
		return
	}
	p.recordOp(ParsedOp{
		Index:      len(p.ops) + 1,
		FilePath:   p.pendingFile,
		Language:   DetectLanguage(p.pendingFile, p.pendingLang),
		Kind:       OpWriteFile,
		Replace:    p.pendingFind,
		ScopeHint:  p.pendingScope,
		HasElision: HasElision(p.pendingFind),
	})
	p.clearPendingFind()
}

func (p *markdownParser) clearPendingFind() {
	p.hasPendingFind = false
	p.pendingFind = ""
	p.pendingKind = ""
	p.pendingExplicit = false
	p.proseAfterFind = false
}

func kindForLabel(label string) OpKind {
	switch label {
	case labelReplaceAll:
		return OpReplaceAll
	case labelInsertBefore:
		return OpInsertBefore
	case labelInsertAfter:
		return OpInsertAfter
	default:
		return OpReplace
	}
}

func isFenceOpen(trimmed string) (char byte, count int, info string, isOpen bool) {
	if len(trimmed) < minFenceLength {
		return 0, 0, "", false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < minFenceLength {
		return 0, 0, "", false
	}
	rest := strings.TrimSpace(trimmed[n:])
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, "", false
	}
	return ch, n, rest, true
}

func isFenceClose(trimmed string, openChar byte, openCount int) bool {
	if len(trimmed) < openCount || trimmed[0] != openChar {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == openChar {
		n++
	}
	if n < openCount {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func parseFenceInfo(info string) (lang, fileHint string) {
	fields := strings.Fields(info)
	if len(fields) == 0 {
		return "", ""
	}
	first := fields[0]
	if strings.Contains(first, ":") {
		parts := strings.SplitN(first, ":", 2)
		return strings.TrimSpace(parts[0]), cleanCandidatePath(parts[1])
	}
	if looksLikePath(first) {
		return "", cleanCandidatePath(first)
	}
	lang = first
	for _, tok := range fields[1:] {
		if strings.HasPrefix(tok, "file=") || strings.HasPrefix(tok, "path=") {
			_, val, _ := strings.Cut(tok, "=")
			return lang, cleanCandidatePath(val)
		}
		if looksLikePath(tok) {
			return lang, cleanCandidatePath(tok)
		}
	}
	return lang, ""
}

func cleanCandidatePath(raw string) string {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.Trim(cleaned, "`\"'()[]<>*,:")
	cleaned = strings.ReplaceAll(cleaned, `\`, "/")
	return strings.TrimPrefix(cleaned, "./")
}

func looksLikePath(tok string) bool {
	cleaned := cleanCandidatePath(tok)
	if cleaned == "" || strings.ContainsAny(cleaned, " \t") {
		return false
	}
	if strings.Contains(cleaned, "/") {
		return true
	}
	base := filepath.Base(cleaned)
	if base == "Makefile" || base == "Dockerfile" || base == "Containerfile" {
		return true
	}
	ext := filepath.Ext(cleaned)
	return len(ext) >= minPathExtLength && len(ext) <= maxPathExtLength
}

func extractFileFromCommentLine(body string) string {
	lines := strings.SplitN(body, "\n", maxCommentProbeLines)
	if len(lines) == 0 {
		return ""
	}
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "#!") {
		return ""
	}
	for _, prefix := range []string{"//", "#", "--", "/*", "<!--"} {
		if !strings.HasPrefix(first, prefix) {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(first, prefix))
		rest = strings.TrimSuffix(rest, "*/")
		rest = strings.TrimSuffix(rest, "-->")
		rest = strings.TrimSpace(rest)
		if strings.HasPrefix(strings.ToLower(rest), fileCommentPrefix) {
			rest = strings.TrimSpace(rest[len(fileCommentPrefix):])
		}
		if strings.HasPrefix(rest, "!") || strings.Contains(rest, "://") || strings.ContainsAny(rest, "=;()") {
			return ""
		}
		if looksLikePath(rest) {
			return cleanCandidatePath(rest)
		}
	}
	return ""
}

func normalizeFenceLang(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	if mapped, ok := fenceLangAliases[low]; ok {
		return mapped
	}
	return low
}

func langsCompatible(first, second string) bool {
	na := normalizeFenceLang(first)
	nb := normalizeFenceLang(second)
	if na == nb {
		return true
	}
	if (na == "javascript" && nb == "jsx") || (na == "jsx" && nb == "javascript") {
		return true
	}
	if (na == "typescript" && nb == "tsx") || (na == "tsx" && nb == "typescript") {
		return true
	}
	return false
}

func isNonTargetFenceForFile(filePath, fenceLang string) bool {
	normFence := normalizeFenceLang(fenceLang)
	if normFence == "" || !nonCodeFenceLangs[normFence] {
		return false
	}
	expected := DetectLanguage(filePath, "")
	if expected == langPlaintext {
		ext := strings.ToLower(filepath.Ext(filePath))
		if (ext == ".txt" && normFence == "text") || (ext == ".log" && normFence == "log") {
			return false
		}
		return false
	}
	return !langsCompatible(expected, normFence)
}

func shouldRejectUnlabeledPair(pendingLang, curLang string, proseBetween bool) bool {
	if pendingLang != "" && curLang == "" {
		return true
	}
	if pendingLang != "" && curLang != "" && !langsCompatible(pendingLang, curLang) {
		return true
	}
	return proseBetween && curLang == ""
}

func isSectionResetLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ") {
		return true
	}
	if len(trimmed) < 3 {
		return false
	}
	ruleChars := 0
	var marker byte
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if ch == ' ' || ch == '\t' {
			continue
		}
		if ch != '-' && ch != '*' && ch != '_' {
			return false
		}
		if marker == 0 {
			marker = ch
		} else if ch != marker {
			return false
		}
		ruleChars++
	}
	return ruleChars >= 3
}

func classifyLabel(line string) string {
	cleaned := strings.TrimSpace(line)
	if cleaned == "" {
		return ""
	}
	cleaned = strings.TrimLeft(cleaned, "#*-•> ")
	if dotIdx := strings.IndexAny(cleaned, ".)"); dotIdx > 0 && dotIdx+1 < len(cleaned) {
		nextCh := cleaned[dotIdx+1]
		if nextCh == ' ' || nextCh == '*' || nextCh == '_' {
			isDigits := true
			for i := 0; i < dotIdx; i++ {
				if cleaned[i] < '0' || cleaned[i] > '9' {
					isDigits = false
					break
				}
			}
			if isDigits {
				cleaned = strings.TrimSpace(cleaned[dotIdx+1:])
			}
		}
	}
	cleaned = strings.ReplaceAll(cleaned, "**", "")
	cleaned = strings.ReplaceAll(cleaned, "__", "")
	cleaned = strings.TrimSpace(cleaned)

	if idx := strings.IndexByte(cleaned, '('); idx > 0 {
		if end := strings.LastIndexByte(cleaned, ')'); end > idx {
			cleaned = strings.TrimSpace(cleaned[:idx]) + strings.TrimSpace(cleaned[end+1:])
		}
	}
	cleaned = strings.TrimRight(strings.TrimSpace(cleaned), ":")
	normalized := strings.ToLower(strings.Join(strings.Fields(cleaned), " "))

	switch normalized {
	case "find", "search", "original", "before", "old", "old code", "current", "current code",
		"bul", "eski", "eski kod", "mevcut", "mevcut kod":
		return labelFind
	case "replace", "replace with", "with", "updated", "after", "new", "new code",
		"değiştir", "degistir", "yeni", "yeni kod", "bununla değiştir", "bununla degistir":
		return labelReplace
	case "replace all", "find and replace all", "tümünü değiştir", "tumunu degistir":
		return labelReplaceAll
	case "delete", "remove", "sil", "kaldır", "kaldir":
		return labelDelete
	case "insert before", "add before", "öncesine ekle", "oncesine ekle":
		return labelInsertBefore
	case "insert after", "add after", "sonrasına ekle", "sonrasina ekle":
		return labelInsertAfter
	case "full file", "new file", "create file", "overwrite", "tam dosya", "yeni dosya":
		return labelWriteFile
	default:
		return ""
	}
}

func extractFilePathFromLine(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	isWriteHint := writeFileIntentRE.MatchString(trimmed)
	if match := headingFileRE.FindStringSubmatch(trimmed); len(match) == 2 {
		return cleanCandidatePath(match[1]), isWriteHint
	}
	if match := inlineFileRE.FindStringSubmatch(trimmed); len(match) == 2 {
		return cleanCandidatePath(match[1]), isWriteHint
	}
	if match := plainLabelPath.FindStringSubmatch(trimmed); len(match) == 2 {
		return cleanCandidatePath(match[1]), isWriteHint
	}
	return "", false
}

func tokenizeSegments(markdown string) []rawSegment {
	normalized := fsutil.NormalizeText(markdown)
	lines := strings.Split(normalized, "\n")
	var segments []rawSegment
	var textBuffer []string

	flushText := func() {
		if len(textBuffer) == 0 {
			return
		}
		segments = append(segments, rawSegment{Kind: segKindText, Text: strings.Join(textBuffer, "\n")})
		textBuffer = nil
	}

	totalLines := len(lines)
	for i := 0; i < totalLines; {
		trimmed := strings.TrimSpace(lines[i])
		if openChar, openCount, info, isOpen := isFenceOpen(trimmed); isOpen {
			flushText()
			seg, nextIdx := collectFenceSegment(lines, i, openChar, openCount, info)
			segments = append(segments, seg)
			i = nextIdx
			continue
		}
		if searchMarkerRE.MatchString(trimmed) {
			flushText()
			seg, nextIdx := collectSearchReplaceSegment(lines, i)
			segments = append(segments, seg)
			i = nextIdx
			continue
		}
		textBuffer = append(textBuffer, lines[i])
		i++
	}
	flushText()
	return segments
}

func collectFenceSegment(lines []string, startIdx int, openChar byte, openCount int, info string) (rawSegment, int) {
	lang, fileHint := parseFenceInfo(info)
	var bodyLines []string
	idx := startIdx + 1
	for idx < len(lines) {
		if isFenceClose(strings.TrimSpace(lines[idx]), openChar, openCount) {
			idx++
			break
		}
		bodyLines = append(bodyLines, lines[idx])
		idx++
	}
	body := strings.Join(bodyLines, "\n")
	if srFind, srReplace, isSR := parseSearchReplaceBlock(body); isSR {
		return rawSegment{
			Kind:      segKindSearchReplace,
			SRFind:    srFind,
			SRReplace: srReplace,
			Fence:     fencedBlock{Lang: lang, FileHint: fileHint, StartLn: startIdx + 1},
		}, idx
	}
	return rawSegment{
		Kind: segKindFence,
		Fence: fencedBlock{
			Lang:     lang,
			FileHint: fileHint,
			Body:     body,
			StartLn:  startIdx + 1,
		},
	}, idx
}

func collectSearchReplaceSegment(lines []string, startIdx int) (rawSegment, int) {
	var findLines, replaceLines []string
	isInReplace := false
	idx := startIdx + 1
	for idx < len(lines) {
		curTrimmed := strings.TrimSpace(lines[idx])
		if !isInReplace && divideMarkerRE.MatchString(curTrimmed) {
			isInReplace = true
			idx++
			continue
		}
		if isInReplace && replaceEndRE.MatchString(curTrimmed) {
			idx++
			break
		}
		if isInReplace {
			replaceLines = append(replaceLines, lines[idx])
		} else {
			findLines = append(findLines, lines[idx])
		}
		idx++
	}
	return rawSegment{
		Kind:      segKindSearchReplace,
		SRFind:    strings.Join(findLines, "\n"),
		SRReplace: strings.Join(replaceLines, "\n"),
		Fence:     fencedBlock{StartLn: startIdx + 1},
	}, idx
}

func parseSearchReplaceBlock(body string) (findText, replaceText string, isMatch bool) {
	lines := strings.Split(body, "\n")
	var findLines, replaceLines []string
	const (
		stateBefore  = 0
		stateSearch  = 1
		stateReplace = 2
	)
	state := stateBefore
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch state {
		case stateBefore:
			if searchMarkerRE.MatchString(trimmed) {
				state = stateSearch
			}
		case stateSearch:
			if divideMarkerRE.MatchString(trimmed) {
				state = stateReplace
			} else {
				findLines = append(findLines, line)
			}
		case stateReplace:
			if replaceEndRE.MatchString(trimmed) {
				return strings.Join(findLines, "\n"), strings.Join(replaceLines, "\n"), true
			}
			replaceLines = append(replaceLines, line)
		}
	}
	return "", "", false
}

func parseDiffHeaderPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if tabIdx := strings.IndexByte(trimmed, '\t'); tabIdx >= 0 {
		trimmed = trimmed[:tabIdx]
	}
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == diffDevNull {
		return diffDevNull
	}
	trimmed = strings.TrimPrefix(trimmed, "a/")
	trimmed = strings.TrimPrefix(trimmed, diffStripPrefix)
	return cleanCandidatePath(trimmed)
}

func parseUnifiedDiff(body, fallbackFile string, startIdx int) []ParsedOp {
	var ops []ParsedOp
	lines := strings.Split(body, "\n")
	currentFile := fallbackFile
	oldPath := ""
	newPath := ""
	opIndex := startIdx

	for i := 0; i < len(lines); {
		line := lines[i]
		if strings.HasPrefix(line, diffOldFilePrefix) {
			oldPath = parseDiffHeaderPath(strings.TrimPrefix(line, diffOldFilePrefix))
			i++
			continue
		}
		if strings.HasPrefix(line, diffNewFilePrefix) {
			newPath = parseDiffHeaderPath(strings.TrimPrefix(line, diffNewFilePrefix))
			if newPath == diffDevNull && oldPath != "" && oldPath != diffDevNull {
				ops = append(ops, ParsedOp{
					Index:    opIndex,
					FilePath: oldPath,
					Language: DetectLanguage(oldPath, ""),
					Kind:     OpDeleteFile,
				})
				opIndex++
			} else if newPath != "" && newPath != diffDevNull {
				currentFile = newPath
			}
			i++
			continue
		}
		if !strings.HasPrefix(line, diffHunkPrefix) {
			i++
			continue
		}
		findBlock, replaceBlock, nextIdx := collectDiffHunk(lines, i+1)
		i = nextIdx
		if newPath == diffDevNull {
			continue
		}
		if findBlock == "" && replaceBlock == "" {
			continue
		}
		if oldPath == diffDevNull && currentFile != "" {
			ops = append(ops, ParsedOp{
				Index:      opIndex,
				FilePath:   currentFile,
				Language:   DetectLanguage(currentFile, ""),
				Kind:       OpWriteFile,
				Replace:    replaceBlock,
				HasElision: HasElision(replaceBlock),
			})
			opIndex++
			continue
		}
		ops = append(ops, ParsedOp{
			Index:      opIndex,
			FilePath:   currentFile,
			Language:   DetectLanguage(currentFile, ""),
			Kind:       OpReplace,
			Find:       findBlock,
			Replace:    replaceBlock,
			HasElision: HasElision(findBlock) || HasElision(replaceBlock),
		})
		opIndex++
	}
	return ops
}

func collectDiffHunk(lines []string, startIdx int) (findBlock, replaceBlock string, nextIdx int) {
	var findLines, replaceLines []string
	idx := startIdx
	for idx < len(lines) {
		line := lines[idx]
		if strings.HasPrefix(line, diffHunkPrefix) ||
			strings.HasPrefix(line, diffOldFilePrefix) ||
			strings.HasPrefix(line, diffNewFilePrefix) ||
			strings.HasPrefix(line, "diff --git ") ||
			strings.HasPrefix(line, "index ") {
			break
		}
		switch {
		case strings.HasPrefix(line, "-"):
			findLines = append(findLines, line[1:])
		case strings.HasPrefix(line, "+"):
			replaceLines = append(replaceLines, line[1:])
		case strings.HasPrefix(line, " "):
			findLines = append(findLines, line[1:])
			replaceLines = append(replaceLines, line[1:])
		case line == diffNoNewlineMeta:
			// Ignore git no-newline marker.
		default:
			findLines = append(findLines, line)
			replaceLines = append(replaceLines, line)
		}
		idx++
	}
	return strings.Join(findLines, "\n"), strings.Join(replaceLines, "\n"), idx
}
