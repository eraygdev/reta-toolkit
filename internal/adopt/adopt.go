package adopt

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	// ManagedStartMarker opens the managed block.
	ManagedStartMarker = "# ===RETA*==="
	// ManagedEndMarker closes the managed block.
	ManagedEndMarker = "# ==========="
	// HIBlock defines the greeting target.
	HIBlock               = "hi:  ## Say hello\n\t@echo \"Hi👋\"\n"
	maxBannerHeadingRunes = 100
	maxPlainHeadingRunes  = 48
	maxDescCommentRunes   = 80
	maxHeadingWords       = 5
	maxTitleCaseWords     = 3
	maxConsecutiveBlanks  = 2
	summaryPreviewLimit   = 5
	templateMakefilePath  = "templates/Makefile"
	baseMatrixPlaceholder = "# === BASE_MATRIX ==="
	includeBaseLine       = "include $(RETA_BASE)"
	headingStartPrefix    = "# === "
	headingEndSuffix      = " ==="
	backupExt             = ".bak"
	defaultFilePerm       = 0o644
)

// AdoptResult summarizes file conversion outcome.
type AdoptResult struct {
	Changed          bool
	Report           Report
	Preview          string
	TargetPath       string
	HasBackup        bool
	CreatedSignature bool
}

const fallbackHeader = `# ===RETA*===
# DO NOT EDIT THIS BLOCK — managed by reta (update with: reta init --update).
#
# Rules & usage:
#   - Help target:        Do NOT define ` + "`help:`" + ` — ` + "`base.mk`" + ` generates a combined ` + "`help`" + ` for all targets.
#   - Base overrides:     Override any base target (e.g. ` + "`clean`" + `, ` + "`up`" + `, ` + "`check`" + `, ` + "`test`" + `) below ` + "`# ===========`" + `.
#   - Section heading:    ` + "`# === Section Name ===`" + ` (shown as a bold yellow header).
#   - Documented target:  ` + "`name:  ## Short description`" + ` (targets without ` + "`##`" + ` run normally, but stay hidden from ` + "`make help`" + `).
#   - Next-step hints:    Place ` + "`# Next 1: <cmd>  <desc>`" + ` (or ` + "`# Next: ...`" + `) directly above a target and
#                         end its recipe with ` + "`@$(NEXT)`" + `. Respects ` + "`RETA_HINTS=off`" + ` and ` + "`reta config hints off`" + `.

_RETA_HOME := $(subst \,/,$(if $(HOME),$(HOME),$(USERPROFILE)))
RETA_BASE := $(_RETA_HOME)/.reta/lib/base.mk
ifeq ($(wildcard $(RETA_BASE)),)
$(info [reta] reta toolkit is not installed.)
$(info Install: $(if $(filter Windows_NT,$(OS)),irm https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.ps1 | iex,curl -fsSL https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.sh | sh))
$(error $(RETA_BASE) missing)
endif
include $(RETA_BASE)
# ===========
`

var (
	targetLineBaseRE   = regexp.MustCompile(`^([A-Za-z0-9_./%-]+(?:\s+[A-Za-z0-9_./%-]+)*)\s*:(.*)$`)
	assignRE           = regexp.MustCompile(`^[A-Za-z0-9_.-]+\s*(?:\?=|:=|\+=|!=|=)`)
	decoratedHeadingRE = regexp.MustCompile(`^#\s*(?:===+|---|###|\*\*\*|═══+|───+|━━━+)\s*(.+?)\s*(?:===+|---|###|\*\*\*|═══+|───+|━━━+)\s*$`)
	bannerLineRE       = regexp.MustCompile(`^#\s*[=\-*#═─━~_]{4,}\s*$`)
	helpEchoCmdRE      = regexp.MustCompile(`^\t\s*@?echo\s+["']\s*(make\s+)?([A-Za-z0-9_.-]+)(?:\s{2,}|\s+[-:]\s+)(.+?)["']\s*$`)
	helpPrintfCmdRE    = regexp.MustCompile(`^\t\s*@?printf\s+["'][^"']*["']\s+["']([A-Za-z0-9_.-]+)["']\s+["'](.+?)["']\s*$`)
	condStartRE        = regexp.MustCompile(`^(?:ifeq|ifneq|ifdef|ifndef)\b`)
	condEndRE          = regexp.MustCompile(`^endif\b`)
	defineStartRE      = regexp.MustCompile(`^(?:override\s+)?define\b`)
	baseTargetDocRE    = regexp.MustCompile(`^([a-zA-Z0-9_.-]+):(?:[^=][^#]*)?##\s*(.*)$`)
	baseCmdRE          = regexp.MustCompile(`^#\s*cmd:\s*(.+)$`)
	halfDecoratedRE    = regexp.MustCompile(`^(?:===+|---|###|\*\*\*)\s*(.+)$`)
)

var redundantDefaults = map[string]bool{
	"SHELL := /bin/bash":    true,
	"SHELL = /bin/bash":     true,
	".DEFAULT_GOAL := help": true,
	".DEFAULT_GOAL = help":  true,
}

var directives = map[string]bool{
	".PHONY":                true,
	".DEFAULT_GOAL":         true,
	".SILENT":               true,
	".IGNORE":               true,
	".EXPORT_ALL_VARIABLES": true,
	".PRECIOUS":             true,
	".SECONDARY":            true,
}

type block struct {
	Kind  string
	Lines []string
}

// Report summarizes Makefile conversion.
type Report struct {
	Headings         []string
	CommentedTargets []string
	AnnotatedTargets []string
	HiddenTargets    []string
	EditHere         []string
}

// Options configures Makefile adoption.
type Options struct {
	DryRun        bool
	NoBackup      bool
	NoHints       bool
	SummaryOnly   bool
	SkipSignature bool
}

func matchTargetLine(line string) (targetsPart, rest string, ok bool) {
	m := targetLineBaseRE.FindStringSubmatch(line)
	if len(m) != 3 {
		return "", "", false
	}
	if len(m[2]) > 0 && (m[2][0] == '=' || m[2][0] == ':') {
		return "", "", false
	}
	return m[1], m[2], true
}

// GenerateBaseMatrix lists base targets.
func GenerateBaseMatrix(baseMK string) string {
	type targetDoc struct {
		name   string
		desc   string
		detail string
	}
	var targets []targetDoc
	maxNameLen := 0
	maxDescLen := 0
	pendingCmd := ""

	for _, raw := range strings.Split(fsutil.NormalizeText(baseMK), "\n") {
		line := strings.TrimSpace(raw)
		if m := baseCmdRE.FindStringSubmatch(line); len(m) == 2 {
			pendingCmd = strings.TrimSpace(m[1])
			continue
		}
		if m := baseTargetDocRE.FindStringSubmatch(line); len(m) == 3 {
			tname := m[1]
			desc := strings.TrimSpace(m[2])
			if tname != "" && !strings.HasPrefix(tname, ".") {
				targets = append(targets, targetDoc{
					name:   tname,
					desc:   desc,
					detail: pendingCmd,
				})
				if len(tname) > maxNameLen {
					maxNameLen = len(tname)
				}
				if len(desc) > maxDescLen {
					maxDescLen = len(desc)
				}
			}
			pendingCmd = ""
			continue
		}
		if line != "" && !strings.HasPrefix(line, "#") {
			pendingCmd = ""
		}
	}
	if len(targets) == 0 {
		return ""
	}

	lines := []string{"# Inherited base targets (from ~/.reta/lib/base.mk):"}
	for _, t := range targets {
		namePad := maxNameLen - len(t.name) + 2
		if namePad < 2 {
			namePad = 2
		}
		if t.detail != "" {
			descPad := maxDescLen - len(t.desc) + 2
			if descPad < 2 {
				descPad = 2
			}
			lines = append(lines, fmt.Sprintf("#   %s%s%s%s-> %s",
				t.name, strings.Repeat(" ", namePad),
				t.desc, strings.Repeat(" ", descPad),
				t.detail))
		} else {
			lines = append(lines, fmt.Sprintf("#   %s%s%s",
				t.name, strings.Repeat(" ", namePad),
				t.desc))
		}
	}
	return strings.Join(lines, "\n")
}

// LoadTemplateHeader builds Makefile template header.
func LoadTemplateHeader(isForAdopt, shouldIncludeHI bool) string {
	matrix := GenerateBaseMatrix(reta.BaseMK)
	shouldAddHI := isForAdopt && shouldIncludeHI

	tplBytes, err := fs.ReadFile(reta.TemplatesFS, templateMakefilePath)
	if err != nil {
		base := fallbackHeader
		if matrix != "" {
			base = strings.Replace(base, ManagedEndMarker, strings.TrimSpace(matrix)+"\n"+ManagedEndMarker, 1)
		}
		if shouldAddHI {
			return strings.TrimRight(base, "\n") + "\n\n" + HIBlock
		}
		return base
	}

	content := fsutil.NormalizeText(string(tplBytes))
	if strings.Contains(content, HIBlock) {
		content = strings.Replace(content, HIBlock, "", 1)
	}

	if strings.Contains(content, baseMatrixPlaceholder) {
		content = strings.ReplaceAll(content, baseMatrixPlaceholder, strings.TrimSpace(matrix))
	} else if matrix != "" && strings.Contains(content, includeBaseLine) {
		content = strings.ReplaceAll(content, includeBaseLine, includeBaseLine+"\n\n"+strings.TrimSpace(matrix))
	}

	if isForAdopt {
		lines := strings.Split(content, "\n")
		for i, ln := range lines {
			if strings.TrimSpace(ln) == ManagedEndMarker {
				content = strings.Join(lines[:i+1], "\n") + "\n"
				break
			}
		}
		if shouldAddHI {
			content = strings.TrimRight(content, "\n \t") + "\n\n" + HIBlock
		}
	}

	return strings.TrimRight(content, "\n \t") + "\n"
}

// LoadManagedBlock returns managed Makefile block.
func LoadManagedBlock() string {
	return LoadTemplateHeader(true, false)
}

var (
	templateManagedLinesOnce sync.Once
	templateManagedLines     map[string]bool
)

func getTemplateManagedLines() map[string]bool {
	templateManagedLinesOnce.Do(func() {
		templateManagedLines = make(map[string]bool)
		tplBytes, err := fs.ReadFile(reta.TemplatesFS, templateMakefilePath)
		if err != nil {
			return
		}
		for _, raw := range strings.Split(fsutil.NormalizeText(string(tplBytes)), "\n") {
			trimmed := strings.TrimSpace(raw)
			if trimmed == ManagedEndMarker {
				break
			}
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				templateManagedLines[trimmed] = true
			}
		}
	})
	return templateManagedLines
}

func isExpectedManagedLine(trimmed string) bool {
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return true
	}
	if getTemplateManagedLines()[trimmed] {
		return true
	}
	switch trimmed {
	case "RETA_BASE := $(HOME)/.reta/lib/base.mk",
		"ifeq ($(wildcard $(RETA_BASE)),)",
		"$(info ❌ [reta] reta toolkit is not installed.)",
		"$(info [reta] reta toolkit is not installed.)",
		"$(info Install: git clone https://github.com/eraygdev/reta-toolkit.git ~/.reta && ~/.reta/install.sh)",
		"$(info Install: $(if $(filter Windows_NT,$(OS)),irm https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.ps1 | iex,curl -fsSL https://raw.githubusercontent.com/eraygdev/reta-toolkit/main/scripts/install.sh | sh))",
		"$(error $(RETA_BASE) missing)",
		"endif",
		"include $(RETA_BASE)":
		return true
	}
	return false
}

func findMarkerIndices(lines []string) (startIdx, endIdx int, err error) {
	startIdx, endIdx = -1, -1
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == ManagedStartMarker && startIdx == -1 {
			startIdx = i
		} else if trimmed == ManagedEndMarker && startIdx != -1 && endIdx == -1 {
			endIdx = i
		}
	}
	if startIdx == -1 && endIdx == -1 {
		for _, raw := range lines {
			if strings.TrimSpace(raw) == ManagedEndMarker {
				return -1, -1, fmt.Errorf("found '%s' without matching '%s'", ManagedEndMarker, ManagedStartMarker)
			}
		}
		return -1, -1, nil
	}
	if startIdx != -1 && endIdx == -1 {
		return -1, -1, fmt.Errorf("found '%s' without matching '%s'", ManagedStartMarker, ManagedEndMarker)
	}
	return startIdx, endIdx, nil
}

func findLegacyHeaderSpan(lines []string) (spanStart, spanEnd int, ok bool) {
	includeIdx := -1
	for i, raw := range lines {
		s := strings.TrimSpace(raw)
		if strings.HasPrefix(s, "#") {
			continue
		}
		if strings.Contains(s, "RETA_BASE") || (strings.Contains(s, "base.mk") && strings.Contains(s, "include")) {
			if strings.HasPrefix(s, "include") {
				includeIdx = i
				break
			}
		}
	}
	if includeIdx == -1 {
		return 0, 0, false
	}

	spanStart = includeIdx
	for i := includeIdx - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if isExpectedManagedLine(s) {
			spanStart = i
			continue
		}
		break
	}

	spanEnd = includeIdx + 1
	inMatrix := false
	for spanEnd < len(lines) {
		s := strings.TrimSpace(lines[spanEnd])
		if s == "" {
			spanEnd++
			continue
		}
		if strings.HasPrefix(s, "# Inherited base targets") {
			inMatrix = true
			spanEnd++
			continue
		}
		if inMatrix && strings.HasPrefix(lines[spanEnd], "#   ") {
			spanEnd++
			continue
		}
		break
	}
	return spanStart, spanEnd, true
}

// UpgradeManagedBlock refreshes managed Makefile block.
func UpgradeManagedBlock(content, newBlock string) (updated string, warnings []string, err error) {
	normalized := fsutil.NormalizeText(content)
	if !AlreadyUsesReta(normalized) {
		return "", nil, fmt.Errorf("Makefile does not use base.mk")
	}

	lines := strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
	newBlockLines := strings.Split(strings.TrimRight(fsutil.NormalizeText(newBlock), "\n"), "\n")

	startIdx, endIdx, err := findMarkerIndices(lines)
	if err != nil {
		return "", nil, err
	}

	if startIdx != -1 {
		for i := startIdx + 1; i < endIdx; i++ {
			trimmed := strings.TrimSpace(lines[i])
			if !isExpectedManagedLine(trimmed) {
				warnings = append(warnings, fmt.Sprintf("custom line %d inside managed block (%s) was replaced; original saved to backup", i+1, trimmed))
			}
		}
		restBody := lines[endIdx+1:]

		combined := make([]string, 0, len(lines)-(endIdx-startIdx+1)+len(newBlockLines))
		combined = append(combined, lines[:startIdx]...)
		combined = append(combined, newBlockLines...)
		combined = append(combined, restBody...)
		return strings.TrimRight(strings.Join(combined, "\n"), "\n \t") + "\n", warnings, nil
	}

	spanStart, spanEnd, found := findLegacyHeaderSpan(lines)
	if !found {
		return "", nil, fmt.Errorf("could not locate RETA_BASE include block in Makefile")
	}

	restBody := lines[spanEnd:]

	combined := make([]string, 0, spanStart+len(newBlockLines)+1+len(restBody))
	combined = append(combined, lines[:spanStart]...)
	combined = append(combined, newBlockLines...)
	if len(restBody) > 0 && strings.TrimSpace(restBody[0]) != "" {
		combined = append(combined, "")
	}
	combined = append(combined, restBody...)

	return strings.TrimRight(strings.Join(combined, "\n"), "\n \t") + "\n", warnings, nil
}

// LoadBaseTargets collects base target names.
func LoadBaseTargets(baseMK string) map[string]bool {
	targets := map[string]bool{"help": true}
	for _, line := range strings.Split(fsutil.NormalizeText(baseMK), "\n") {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		targetsPart, _, ok := matchTargetLine(line)
		if !ok {
			continue
		}
		for _, name := range strings.Fields(targetsPart) {
			if !directives[name] && !strings.HasPrefix(name, ".") && name != "check" && name != "test" {
				targets[name] = true
			}
		}
	}
	return targets
}

// AlreadyUsesReta checks for base.mk.
func AlreadyUsesReta(text string) bool {
	for _, raw := range strings.Split(fsutil.NormalizeText(text), "\n") {
		s := strings.TrimSpace(raw)
		if strings.HasPrefix(s, "#") {
			continue
		}
		if strings.Contains(s, "RETA_BASE") || (strings.Contains(s, "base.mk") && strings.Contains(s, "include")) {
			return true
		}
	}
	return false
}

func splitBlocks(lines []string) []block {
	var blocks []block
	n := len(lines)
	for i := 0; i < n; {
		line := lines[i]
		stripped := strings.TrimSpace(line)

		if stripped == "" {
			blocks = append(blocks, block{Kind: "blank", Lines: []string{line}})
			i++
			continue
		}

		if condStartRE.MatchString(stripped) {
			chunk := []string{line}
			depth := 1
			i++
			for i < n && depth > 0 {
				cur := lines[i]
				cs := strings.TrimSpace(cur)
				if condStartRE.MatchString(cs) {
					depth++
				} else if condEndRE.MatchString(cs) {
					depth--
				}
				chunk = append(chunk, cur)
				i++
			}
			blocks = append(blocks, block{Kind: "directive", Lines: chunk})
			continue
		}

		if defineStartRE.MatchString(stripped) {
			chunk := []string{line}
			i++
			for i < n {
				cur := lines[i]
				chunk = append(chunk, cur)
				i++
				if strings.TrimSpace(cur) == "endef" {
					break
				}
			}
			blocks = append(blocks, block{Kind: "directive", Lines: chunk})
			continue
		}

		if strings.HasPrefix(stripped, "#") {
			blocks = append(blocks, block{Kind: "comment", Lines: []string{line}})
			i++
			continue
		}

		if !strings.HasPrefix(line, "\t") && assignRE.MatchString(line) {
			chunk, nextIdx := collectLineContinuation(lines, i)
			blocks = append(blocks, block{Kind: "directive", Lines: chunk})
			i = nextIdx
			continue
		}

		if !strings.HasPrefix(line, "\t") {
			if targetsPart, _, ok := matchTargetLine(line); ok {
				fields := strings.Fields(targetsPart)
				firstTok := ""
				if len(fields) > 0 {
					firstTok = fields[0]
				}
				if directives[firstTok] || strings.HasPrefix(firstTok, ".") {
					chunk, nextIdx := collectLineContinuation(lines, i)
					blocks = append(blocks, block{Kind: "directive", Lines: chunk})
					i = nextIdx
					continue
				}
				chunk, nextIdx := collectTargetBlock(lines, i)
				blocks = append(blocks, block{Kind: "target", Lines: chunk})
				i = nextIdx
				continue
			}
		}

		blocks = append(blocks, block{Kind: "raw", Lines: []string{line}})
		i++
	}
	return blocks
}

func collectLineContinuation(lines []string, idx int) ([]string, int) {
	chunk := []string{lines[idx]}
	n := len(lines)
	for strings.HasSuffix(strings.TrimRight(chunk[len(chunk)-1], " \t"), `\`) && idx+1 < n {
		idx++
		chunk = append(chunk, lines[idx])
	}
	return chunk, idx + 1
}

func collectTargetBlock(lines []string, idx int) ([]string, int) {
	chunk, i := collectLineContinuation(lines, idx)
	n := len(lines)
	for i < n {
		nxt := lines[i]
		if strings.HasPrefix(nxt, "\t") {
			recipeChunk, nextIdx := collectLineContinuation(lines, i)
			chunk = append(chunk, recipeChunk...)
			i = nextIdx
			continue
		}
		if strings.TrimSpace(nxt) != "" {
			break
		}
		look := i + 1
		for look < n && strings.TrimSpace(lines[look]) == "" {
			look++
		}
		if look < n && strings.HasPrefix(lines[look], "\t") {
			chunk = append(chunk, nxt)
			i++
			continue
		}
		break
	}
	return chunk, i
}

func collectTargetNames(blocks []block) map[string]bool {
	names := make(map[string]bool)
	for _, b := range blocks {
		if b.Kind != "target" || len(b.Lines) == 0 {
			continue
		}
		if targetsPart, _, ok := matchTargetLine(b.Lines[0]); ok {
			for _, name := range strings.Fields(targetsPart) {
				names[name] = true
			}
		}
	}
	return names
}

func extractHelpDescriptions(blocks []block) map[string]string {
	known := collectTargetNames(blocks)
	descs := make(map[string]string)
	for _, b := range blocks {
		if b.Kind != "target" || len(b.Lines) == 0 {
			continue
		}
		targetsPart, _, ok := matchTargetLine(b.Lines[0])
		if !ok {
			continue
		}
		hasHelp := false
		for _, n := range strings.Fields(targetsPart) {
			if n == "help" {
				hasHelp = true
				break
			}
		}
		if !hasHelp {
			continue
		}
		for _, line := range b.Lines[1:] {
			if m := helpEchoCmdRE.FindStringSubmatch(line); len(m) == 4 {
				hasMakePrefix := m[1] != ""
				tname := strings.TrimSpace(m[2])
				desc := strings.TrimRight(strings.TrimSpace(m[3]), `"'`)
				if !hasMakePrefix && !known[tname] {
					continue
				}
				if tname != "" && desc != "" {
					if _, exists := descs[tname]; !exists {
						descs[tname] = desc
					}
				}
				continue
			}
			if m := helpPrintfCmdRE.FindStringSubmatch(line); len(m) == 3 {
				tname := strings.TrimSpace(m[1])
				desc := strings.TrimRight(strings.TrimSpace(m[2]), `"'`)
				if tname != "" && desc != "" {
					if _, exists := descs[tname]; !exists {
						descs[tname] = desc
					}
				}
			}
		}
	}
	return descs
}

func nextNonBlankKind(blocks []block, idx int) string {
	for j := idx + 1; j < len(blocks); j++ {
		if blocks[j].Kind == "blank" {
			continue
		}
		if blocks[j].Kind == "comment" && bannerLineRE.MatchString(strings.TrimSpace(blocks[j].Lines[0])) {
			continue
		}
		return blocks[j].Kind
	}
	return ""
}

func classifyHeading(blocks []block, idx int) (status, title string) {
	line := strings.TrimSpace(blocks[idx].Lines[0])
	if bannerLineRE.MatchString(line) {
		return "banner", ""
	}
	if m := decoratedHeadingRE.FindStringSubmatch(line); len(m) == 2 {
		t := strings.TrimSpace(m[1])
		if t != "" && !strings.HasPrefix(strings.ToLower(t), "edit_here") {
			return "heading", t
		}
	}

	text := strings.TrimSpace(strings.TrimLeft(line, "#"))
	if text == "" {
		return "normal", ""
	}

	isPrevBanner := idx > 0 && blocks[idx-1].Kind == "comment" && bannerLineRE.MatchString(strings.TrimSpace(blocks[idx-1].Lines[0]))
	isPrevBlankOrBanner := idx == 0 || blocks[idx-1].Kind == "blank" || isPrevBanner
	isNextBanner := idx+1 < len(blocks) && blocks[idx+1].Kind == "comment" && bannerLineRE.MatchString(strings.TrimSpace(blocks[idx+1].Lines[0]))

	runeLen := utf8.RuneCountInString(text)
	if isPrevBanner && isNextBanner && runeLen <= maxBannerHeadingRunes {
		return "heading", text
	}
	if runeLen > maxPlainHeadingRunes {
		return "normal", ""
	}

	nxt := nextNonBlankKind(blocks, idx)
	words := strings.Fields(text)
	hasLetter := strings.IndexFunc(text, unicode.IsLetter) >= 0
	isAllUpper := text == strings.ToUpper(text) && hasLetter && len(words) <= maxHeadingWords && !strings.Contains(text, "=") && !strings.Contains(text, ":")

	if isAllUpper && isPrevBlankOrBanner && nxt == "target" {
		return "heading", text
	}
	if isAllUpper && isPrevBlankOrBanner {
		return "uncertain", text
	}

	if m := halfDecoratedRE.FindStringSubmatch(text); len(m) == 2 {
		cand := strings.TrimSpace(m[1])
		if cand != "" {
			return "uncertain", cand
		}
	}

	isAllTitleCase := len(words) >= 1 && len(words) <= maxTitleCaseWords
	if isAllTitleCase {
		for _, w := range words {
			r, _ := utf8.DecodeRuneInString(w)
			if r == utf8.RuneError || !unicode.IsLetter(r) || !unicode.IsUpper(r) {
				isAllTitleCase = false
				break
			}
		}
	}
	if isAllTitleCase && !strings.HasSuffix(text, ".") && !strings.Contains(text, "=") && !strings.Contains(text, ":") && isPrevBlankOrBanner && nxt == "target" {
		return "uncertain", text
	}
	return "normal", ""
}

func adjacentCommentDesc(blocks []block, targetIdx int) string {
	var comments []string
	for j := targetIdx - 1; j >= 0 && blocks[j].Kind == "comment"; j-- {
		status, _ := classifyHeading(blocks, j)
		if status != "normal" {
			return ""
		}
		text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(blocks[j].Lines[0]), "#"))
		comments = append(comments, text)
	}
	if len(comments) == 0 {
		return ""
	}
	for i, j := 0, len(comments)-1; i < j; i, j = i+1, j-1 {
		comments[i], comments[j] = comments[j], comments[i]
	}
	for _, text := range comments {
		if text == "" {
			continue
		}
		low := strings.ToLower(text)
		if strings.HasPrefix(low, "usage:") || strings.HasPrefix(low, "[reta]") || strings.HasPrefix(low, "edit_here") {
			continue
		}
		if utf8.RuneCountInString(text) <= maxDescCommentRunes {
			return text
		}
	}
	return ""
}

func convertTargetHeader(headerLine string, helpDescs map[string]string, fallbackDesc string) (string, string) {
	targetsPart, rest, ok := matchTargetLine(headerLine)
	if !ok {
		return "existing", headerLine
	}
	if strings.Contains(rest, "##") {
		return "existing", headerLine
	}
	if idx := strings.Index(rest, "#"); idx >= 0 {
		before := rest[:idx]
		comment := strings.TrimSpace(rest[idx+1:])
		if comment != "" {
			return "annotated", fmt.Sprintf("%s:%s  ## %s", targetsPart, strings.TrimRight(before, " \t"), comment)
		}
		return "existing", headerLine
	}

	names := strings.Fields(targetsPart)
	if len(names) == 1 {
		if desc, ok := helpDescs[names[0]]; ok && desc != "" {
			sep := "  "
			if strings.HasSuffix(rest, " ") {
				sep = " "
			}
			return "annotated", fmt.Sprintf("%s:%s%s## %s", targetsPart, strings.TrimRight(rest, " \t"), sep, desc)
		}
	}

	cleanRest := strings.TrimRight(strings.SplitN(rest, "#", 2)[0], " \t")
	sep := "  "
	if strings.HasSuffix(cleanRest, " ") {
		sep = " "
	}
	if fallbackDesc != "" {
		return "annotated", fmt.Sprintf("%s:%s%s## %s", targetsPart, cleanRest, sep, fallbackDesc)
	}
	return "placeholder", fmt.Sprintf("%s:%s%s## EDIT_HERE: add description", targetsPart, cleanRest, sep)
}

// ConvertMakefile migrates Makefile content.
func ConvertMakefile(content string, baseTargets map[string]bool, headerBlock string) (string, Report) {
	normalized := fsutil.NormalizeText(content)
	lines := strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
	blocks := splitBlocks(lines)
	helpDescs := extractHelpDescriptions(blocks)

	if collectTargetNames(blocks)["hi"] && strings.Contains(headerBlock, strings.TrimRight(HIBlock, "\n")) {
		headerBlock = strings.ReplaceAll(headerBlock, HIBlock, "")
		headerBlock = strings.ReplaceAll(headerBlock, strings.TrimRight(HIBlock, "\n"), "")
	}

	var report Report
	outLines := []string{strings.TrimRight(headerBlock, "\n"), ""}

	skipLeadingBlanks := true
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		if skipLeadingBlanks && b.Kind == "blank" {
			continue
		}
		skipLeadingBlanks = false

		switch b.Kind {
		case "comment":
			status, title := classifyHeading(blocks, i)
			switch status {
			case "banner":
				prevH := false
				if i-1 >= 0 && blocks[i-1].Kind == "comment" {
					st, _ := classifyHeading(blocks, i-1)
					prevH = st == "heading"
				}
				nextH := false
				if i+1 < len(blocks) && blocks[i+1].Kind == "comment" {
					st, _ := classifyHeading(blocks, i+1)
					nextH = st == "heading"
				}
				if prevH || nextH {
					continue
				}
				outLines = append(outLines, b.Lines...)
			case "heading":
				outLines = append(outLines, fmt.Sprintf("# === %s ===", title))
				report.Headings = append(report.Headings, title)
			case "uncertain":
				outLines = append(outLines, fmt.Sprintf("# EDIT_HERE: verify if '%s' is a section heading -> # === %s ===", title, title))
				outLines = append(outLines, b.Lines...)
				report.EditHere = append(report.EditHere, "Possible section heading: "+title)
			default:
				outLines = append(outLines, b.Lines...)
			}

		case "target":
			targetsPart, _, ok := matchTargetLine(b.Lines[0])
			var names []string
			if ok {
				names = strings.Fields(targetsPart)
			}
			var colliding []string
			for _, n := range names {
				if baseTargets[n] {
					colliding = append(colliding, n)
				}
			}

			if len(colliding) > 0 {
				joined := strings.Join(colliding, ", ")
				if len(colliding) == 1 && colliding[0] == "help" {
					outLines = append(outLines, "# [reta] Commented out old 'help' target (base.mk provides combined help)")
				} else {
					outLines = append(outLines, fmt.Sprintf("# [reta] Commented out '%s' (provided by base.mk; uncomment to override)", joined))
				}
				for _, ln := range b.Lines {
					if ln != "" {
						outLines = append(outLines, "# "+ln)
					} else {
						outLines = append(outLines, "#")
					}
				}
				report.CommentedTargets = append(report.CommentedTargets, colliding...)
			} else {
				fallbackDesc := adjacentCommentDesc(blocks, i)
				status, newHead := convertTargetHeader(b.Lines[0], helpDescs, fallbackDesc)
				if status == "annotated" && len(names) > 0 {
					report.AnnotatedTargets = append(report.AnnotatedTargets, names[0])
				} else if status == "placeholder" && len(names) > 0 {
					report.HiddenTargets = append(report.HiddenTargets, names[0])
					report.EditHere = append(report.EditHere, "Missing description on target: "+names[0])
				}
				outLines = append(outLines, newHead)
				outLines = append(outLines, b.Lines[1:]...)
			}

		case "directive":
			if len(b.Lines) == 1 {
				norm := strings.Join(strings.Fields(b.Lines[0]), " ")
				if redundantDefaults[norm] {
					outLines = append(outLines, fmt.Sprintf("# [reta] Commented redundant '%s' (defined in base.mk)", norm))
					outLines = append(outLines, "# "+b.Lines[0])
					continue
				}
			}
			outLines = append(outLines, b.Lines...)

		default:
			outLines = append(outLines, b.Lines...)
		}
	}

	bodyLines := outLines[1:]
	demoteEmptyHeadings(bodyLines, &report)
	cleaned := collapseBlankLines(append([]string{outLines[0]}, bodyLines...))
	result := strings.TrimRight(strings.Join(cleaned, "\n"), "\n \t") + "\n"
	return result, report
}

func demoteEmptyHeadings(bodyLines []string, report *Report) {
	var boundaryIndices []int
	for idx, ln := range bodyLines {
		if (strings.HasPrefix(ln, "# === ") && strings.HasSuffix(ln, " ===")) || strings.HasPrefix(ln, "# EDIT_HERE: verify if ") {
			boundaryIndices = append(boundaryIndices, idx)
		}
	}
	for pos, hIdx := range boundaryIndices {
		lnHead := bodyLines[hIdx]
		if !strings.HasPrefix(lnHead, headingStartPrefix) || !strings.HasSuffix(lnHead, headingEndSuffix) {
			continue
		}
		title := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(lnHead, headingStartPrefix), headingEndSuffix))
		endIdx := len(bodyLines)
		if pos+1 < len(boundaryIndices) {
			endIdx = boundaryIndices[pos+1]
		}
		if sectionHasActiveTargets(title, bodyLines[hIdx+1:endIdx]) {
			continue
		}
		bodyLines[hIdx] = "# " + title
		for idx, h := range report.Headings {
			if h == title {
				report.Headings = append(report.Headings[:idx], report.Headings[idx+1:]...)
				break
			}
		}
	}
}

func sectionHasActiveTargets(title string, sectionSlice []string) bool {
	if strings.ToUpper(title) == "HELP" {
		for _, ln := range sectionSlice {
			if strings.HasPrefix(ln, "# [reta] Commented out old 'help' target") {
				return false
			}
		}
	}
	for _, ln := range sectionSlice {
		if strings.TrimSpace(ln) == "" || strings.HasPrefix(ln, "#") || strings.HasPrefix(ln, "\t") || assignRE.MatchString(ln) {
			continue
		}
		if tp, _, ok := matchTargetLine(ln); ok {
			fields := strings.Fields(tp)
			if len(fields) > 0 && !directives[fields[0]] && !strings.HasPrefix(fields[0], ".") {
				return true
			}
		}
	}
	return false
}

func collapseBlankLines(lines []string) []string {
	var cleaned []string
	blankRun := 0
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			blankRun++
			if blankRun <= maxConsecutiveBlanks {
				cleaned = append(cleaned, "")
			}
		} else {
			blankRun = 0
			cleaned = append(cleaned, ln)
		}
	}
	return cleaned
}

func fmtList(items []string, limit int) string {
	if len(items) <= limit {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(items[:limit], ", "), len(items)-limit)
}

// AdoptFile converts a Makefile file.
func AdoptFile(targetPath string, opts Options) (AdoptResult, error) {
	rawBytes, err := os.ReadFile(targetPath)
	if err != nil {
		return AdoptResult{}, fmt.Errorf("reading %s: %w", targetPath, err)
	}
	original := string(rawBytes)
	if AlreadyUsesReta(original) {
		return AdoptResult{Changed: false, TargetPath: targetPath}, nil
	}

	baseTargets := LoadBaseTargets(reta.BaseMK)
	normalized := fsutil.NormalizeText(original)
	blocks := splitBlocks(strings.Split(strings.TrimSuffix(normalized, "\n"), "\n"))
	hasCustomHI := collectTargetNames(blocks)["hi"]
	headerBlock := LoadTemplateHeader(true, !hasCustomHI)

	converted, report := ConvertMakefile(original, baseTargets, headerBlock)
	result := AdoptResult{
		Changed:    true,
		Report:     report,
		TargetPath: targetPath,
	}
	if opts.DryRun {
		result.Preview = converted
		return result, nil
	}

	backupPath := targetPath + backupExt
	if !opts.NoBackup {
		if bErr := os.WriteFile(backupPath, rawBytes, defaultFilePerm); bErr != nil {
			return AdoptResult{}, fmt.Errorf("writing backup %s: %w", backupPath, bErr)
		}
		result.HasBackup = true
	}
	if wErr := os.WriteFile(targetPath, []byte(converted), defaultFilePerm); wErr != nil {
		return AdoptResult{}, fmt.Errorf("writing %s: %w", targetPath, wErr)
	}

	projectDir := filepath.Dir(targetPath)
	if !opts.SkipSignature && retasign.ReadSignatureID(projectDir) == "" {
		if _, sigErr := retasign.WriteSignature(projectDir); sigErr != nil {
			return AdoptResult{}, fmt.Errorf("writing %s: %w", retasign.SignFilename, sigErr)
		}
		result.CreatedSignature = true
	}
	return result, nil
}

func printAdoptResult(result AdoptResult, opts Options) {
	palette := ui.Colors()
	name := filepath.Base(result.TargetPath)
	if !result.Changed {
		if !opts.SummaryOnly {
			ui.StatusSkip(os.Stdout, fmt.Sprintf("%s (already uses base.mk)", name))
		}
		return
	}

	if opts.DryRun {
		fmt.Printf("%s--- dry run: %s ---%s\n", palette.Dim, result.TargetPath, palette.Reset)
		fmt.Print(result.Preview)
		fmt.Printf("%s--- end ---%s\n", palette.Dim, palette.Reset)
	} else if !opts.SummaryOnly {
		ui.StatusOK(os.Stdout, fmt.Sprintf("converted %s", name))
		if result.HasBackup {
			ui.PrintDim(os.Stdout, fmt.Sprintf("backup: %s", name+backupExt))
		}
		if result.CreatedSignature {
			ui.StatusOK(os.Stdout, fmt.Sprintf("created %s", retasign.SignFilename))
		}
	}

	if !opts.SummaryOnly {
		fmt.Println("")
	}
	rep := result.Report
	if len(rep.Headings) > 0 {
		fmt.Printf("  %sHeadings:%s          %s\n", palette.Cyan, palette.Reset, fmtList(rep.Headings, summaryPreviewLimit))
	}
	if len(rep.AnnotatedTargets) > 0 {
		fmt.Printf("  %sAdded '##': %s       %s\n", palette.Cyan, palette.Reset, fmtList(rep.AnnotatedTargets, summaryPreviewLimit))
	}
	if len(rep.HiddenTargets) > 0 {
		fmt.Printf("  %sNeeds description:%s %s %s(marked with EDIT_HERE)%s\n", palette.Yellow, palette.Reset, fmtList(rep.HiddenTargets, summaryPreviewLimit), palette.Dim, palette.Reset)
	}
	if len(rep.CommentedTargets) > 0 {
		fmt.Printf("  %sCommented out:%s     %s %s(already in base.mk; uncomment to override)%s\n", palette.Yellow, palette.Reset, fmtList(rep.CommentedTargets, summaryPreviewLimit), palette.Dim, palette.Reset)
	}
	if len(rep.EditHere) > 0 {
		fmt.Printf("  %sReview EDIT_HERE:%s  %d item(s) marked in %s\n", palette.Yellow, palette.Reset, len(rep.EditHere), name)
	}

	if !opts.NoHints {
		steps := []string{"make help          Verify converted targets and headings"}
		if len(rep.EditHere) > 0 {
			steps = append(steps, fmt.Sprintf("grep EDIT_HERE %s   Review marked items", name))
		}
		if !opts.DryRun && result.HasBackup {
			steps = append(steps, fmt.Sprintf("rm %s%s     Remove backup once verified", name, backupExt))
		}
		ui.NextSteps(steps)
	}
}

func printHelp() {
	fmt.Println("Usage: reta adopt-makefile [TARGET] [options]")
	fmt.Println("")
	fmt.Println("Convert an existing Makefile to use ~/.reta/lib/base.mk.")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  -n, --dry-run       Preview without modifying")
	fmt.Println("      --no-backup     Skip creating Makefile.bak")
	fmt.Println("      --no-hints      Suppress Next steps output")
	fmt.Println("      --summary-only  Print only conversion summary")
	fmt.Println("  -h, --help          Show this help message")
}

// Run executes adopt-makefile.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldShowHelp bool
	var opts Options

	parser.Bool(&shouldShowHelp, "help", "h")
	parser.Bool(&opts.DryRun, "dry-run", "n")
	parser.Bool(&opts.NoBackup, "no-backup", "")
	parser.Bool(&opts.NoHints, "no-hints", "")
	parser.Bool(&opts.SummaryOnly, "summary-only", "")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if shouldShowHelp {
		printHelp()
		return nil
	}

	target := "Makefile"
	if len(pos) == 1 {
		target = pos[0]
	} else if len(pos) > 1 {
		return cli.Exit(2, "unexpected argument: %s", pos[1])
	}

	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return cli.Exit(1, "%s not found.", target)
	}

	result, adoptErr := AdoptFile(target, opts)
	if adoptErr != nil {
		return cli.Wrap(1, adoptErr, "adopting %s", target)
	}
	printAdoptResult(result, opts)
	return nil
}
