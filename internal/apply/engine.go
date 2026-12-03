package apply

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
)

const (
	// ScopeWeb isolates Web UI undo/redo history.
	ScopeWeb = "web"
	// ScopeHUD isolates HUD undo/redo history.
	ScopeHUD = "hud"
	// ScopeGlobal tracks global CLI undo/redo history.
	ScopeGlobal = "global"

	undoSubDir             = "undo"
	undoStepsDir           = "steps"
	undoBeforeDir          = "before"
	undoAfterDir           = "after"
	undoStateFile          = "state.json"
	undoMetaFile           = "meta.json"
	maxUndoSteps           = 20
	tokenByteLength        = 16
	stepTokenBytes         = 4
	utf8BOM                = "\xef\xbb\xbf"
	minShrinkWarnBytes     = 500
	maxWorkspaceScanFiles  = 5000
	maxBasenameSuggestions = 3
	maxPathlessProbeBytes  = 512 * 1024
	minPathlessTokens      = 5
)

var indexSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".venv": true,
	"venv": true, "dist": true, "build": true, "target": true,
	"exports": true, "__pycache__": true,
}

var protectedPaths = map[string]bool{
	".env":      true,
	".retasign": true,
	"go.sum":    true,
	".git":      true,
}

type undoScopeIndex struct {
	Undo []string `json:"undo"`
	Redo []string `json:"redo"`
}

type undoFileRecord struct {
	RelPosix    string      `json:"rel_posix"`
	BeforeExist bool        `json:"before_exist"`
	AfterExist  bool        `json:"after_exist"`
	BeforeMode  os.FileMode `json:"before_mode,omitempty"`
	AfterMode   os.FileMode `json:"after_mode,omitempty"`
}

type undoStepMeta struct {
	ID         string           `json:"id"`
	Root       string           `json:"root"`
	AppliedIDs []string         `json:"applied_ids"`
	Files      []undoFileRecord `json:"files"`
}

type undoFileSnapshot struct {
	AbsPath     string
	RelPosix    string
	BeforeExist bool
	BeforeBytes []byte
	BeforeMode  os.FileMode
	AfterExist  bool
	AfterBytes  []byte
	AfterMode   os.FileMode
}

type fileMutation struct {
	absPath      string
	shouldDelete bool
	content      []byte
	mode         os.FileMode
	opIDs        []string
}

// GenerateSessionToken creates session token.
func GenerateSessionToken() (string, error) {
	b := make([]byte, tokenByteLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating session token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func generateStepID() string {
	b := make([]byte, stepTokenBytes)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(b))
}

func normalizeScope(scope string) string {
	switch scope {
	case ScopeHUD, ScopeGlobal:
		return scope
	default:
		return ScopeWeb
	}
}

func isProtectedTarget(base, relPosix string) bool {
	if protectedPaths[base] || strings.HasPrefix(relPosix, ".git/") {
		return true
	}
	return fsutil.IsEnvSecretFile(base)
}

func resolveSafeProjectPath(root, rawPath string) (abs string, rel string, err error) {
	clean := strings.TrimSpace(rawPath)
	clean = strings.Trim(clean, "`\"'")
	clean = filepath.FromSlash(clean)
	if clean == "" {
		return "", "", fmt.Errorf("target file path is empty")
	}

	resolvedRoot := paths.ResolveAbs(root)
	absPath := filepath.Clean(filepath.Join(resolvedRoot, clean))
	resolvedTarget, symErr := paths.ResolveExistingAncestor(absPath)
	if symErr != nil {
		return "", "", fmt.Errorf("resolving path '%s': %w", rawPath, symErr)
	}

	if !paths.IsWithinDir(resolvedRoot, resolvedTarget, false) {
		return "", "", fmt.Errorf("path '%s' escapes project root", rawPath)
	}
	relPath, err := filepath.Rel(resolvedRoot, resolvedTarget)
	if err != nil {
		return "", "", fmt.Errorf("path '%s' escapes project root", rawPath)
	}

	relPosix := filepath.ToSlash(relPath)
	base := filepath.Base(resolvedTarget)
	if isProtectedTarget(base, relPosix) {
		return "", "", fmt.Errorf("modifying protected file '%s' is disallowed", relPosix)
	}
	return resolvedTarget, relPosix, nil
}

func scopeDirPath(scope string) (string, error) {
	cacheDir, err := paths.CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheDir, undoSubDir, normalizeScope(scope)), nil
}

func loadScopeIndex(scopeDir string) undoScopeIndex {
	var idx undoScopeIndex
	raw, err := os.ReadFile(filepath.Join(scopeDir, undoStateFile))
	if err != nil {
		return idx
	}
	_ = json.Unmarshal(raw, &idx)
	return idx
}

func saveScopeIndex(scopeDir string, idx undoScopeIndex) error {
	encoded, err := json.Marshal(idx)
	if err != nil {
		return fmt.Errorf("encoding undo state: %w", err)
	}
	return fsutil.WritePrivateFile(filepath.Join(scopeDir, undoStateFile), encoded)
}

// ClearScopeHistory removes undo/redo history for a scope.
func ClearScopeHistory(scope string) error {
	scopeDir, err := scopeDirPath(scope)
	if err != nil {
		return err
	}
	if rmErr := os.RemoveAll(scopeDir); rmErr != nil {
		return fmt.Errorf("clearing %s undo cache: %w", scope, rmErr)
	}
	return nil
}

func scopeUndoRedoFlags(scope string) (hasUndo, hasRedo bool) {
	scopeDir, err := scopeDirPath(scope)
	if err != nil {
		return false, false
	}
	idx := loadScopeIndex(scopeDir)
	return len(idx.Undo) > 0, len(idx.Redo) > 0
}

// AnalyzeWorkspace analyzes parsed edits using global undo state.
func AnalyzeWorkspace(root string, rawOps []ParsedOp) (AnalyzeResult, error) {
	return AnalyzeWorkspaceForScope(root, rawOps, ScopeGlobal)
}

type diskFileState struct {
	Text   string
	Exists bool
}

type workspaceIndex struct {
	byBasename  map[string][]string
	allRelPaths []string
}

type resolvedTarget struct {
	absPath            string
	relPath            string
	diskState          diskFileState
	resolvedByBasename bool
	inferredPathless   bool
	ambiguousMatches   []string
	warnings           []string
}

type workspaceTracker struct {
	root            string
	index           *workspaceIndex
	diskFiles       map[string]diskFileState
	virtualFiles    map[string]diskFileState
	virtualModified map[string]bool
	virtualAuthors  map[string][]string
}

func newWorkspaceTracker(root string) *workspaceTracker {
	return &workspaceTracker{
		root:            root,
		diskFiles:       make(map[string]diskFileState),
		virtualFiles:    make(map[string]diskFileState),
		virtualModified: make(map[string]bool),
		virtualAuthors:  make(map[string][]string),
	}
}

func (wt *workspaceTracker) ensureIndex() *workspaceIndex {
	if wt.index == nil {
		wt.index = buildWorkspaceIndex(wt.root)
	}
	return wt.index
}

func (wt *workspaceTracker) loadDisk(abs string) (diskFileState, error) {
	if st, ok := wt.diskFiles[abs]; ok {
		return st, nil
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			st := diskFileState{Exists: false}
			wt.diskFiles[abs] = st
			if _, exists := wt.virtualFiles[abs]; !exists {
				wt.virtualFiles[abs] = st
			}
			return st, nil
		}
		return diskFileState{}, err
	}
	st := diskFileState{Text: fsutil.NormalizeText(string(raw)), Exists: true}
	wt.diskFiles[abs] = st
	if _, exists := wt.virtualFiles[abs]; !exists {
		wt.virtualFiles[abs] = st
	}
	return st, nil
}

func (wt *workspaceTracker) currentVirtual(abs string) (diskFileState, error) {
	if st, ok := wt.virtualFiles[abs]; ok {
		return st, nil
	}
	return wt.loadDisk(abs)
}

func (wt *workspaceTracker) resolveSinglePath(rawPath string, allowBasename bool) (resolvedTarget, error) {
	absPath, relPath, err := resolveSafeProjectPath(wt.root, rawPath)
	if err != nil {
		return resolvedTarget{}, err
	}
	diskState, readErr := wt.loadDisk(absPath)
	if readErr != nil {
		return resolvedTarget{}, fmt.Errorf("Reading file: %w", readErr)
	}
	target := resolvedTarget{
		absPath:   absPath,
		relPath:   relPath,
		diskState: diskState,
	}
	if !diskState.Exists && allowBasename && !strings.Contains(relPath, "/") {
		idx := wt.ensureIndex()
		matches := idx.byBasename[filepath.Base(relPath)]
		if len(matches) == 1 {
			candAbs, candRel, candErr := resolveSafeProjectPath(wt.root, matches[0])
			if candErr == nil {
				if candState, candReadErr := wt.loadDisk(candAbs); candReadErr == nil && candState.Exists {
					target.absPath = candAbs
					target.relPath = candRel
					target.diskState = candState
					target.resolvedByBasename = true
					target.warnings = append(target.warnings, fmt.Sprintf("Resolved filename '%s' to '%s'.", rawPath, candRel))
				}
			}
		} else if len(matches) > 1 {
			target.ambiguousMatches = matches
		}
	}
	return target, nil
}

func (wt *workspaceTracker) probeTargetMatches(target resolvedTarget, op ParsedOp) (int, MatchMethod) {
	if target.diskState.Exists {
		cands, score, method, _ := LocateMatches(target.diskState.Text, op)
		if method == MethodAlreadyApplied || len(cands) > 0 {
			return score, method
		}
	}
	if wt.virtualModified[target.absPath] {
		if vState, err := wt.currentVirtual(target.absPath); err == nil && vState.Exists {
			cands, score, method, _ := LocateMatches(vState.Text, op)
			if method == MethodAlreadyApplied || len(cands) > 0 {
				return score, method
			}
		}
	}
	return 0, MethodNone
}

func (wt *workspaceTracker) resolveMultiCandidateTarget(op ParsedOp, primary resolvedTarget) resolvedTarget {
	if len(op.CandidateFiles) <= 1 || op.Kind == OpWriteFile || op.Kind == OpDeleteFile {
		return primary
	}

	type scoredCandidate struct {
		target resolvedTarget
		score  int
		method MatchMethod
		idx    int
	}

	var strong []scoredCandidate
	var bestFuzzy *scoredCandidate

	for i, rawCand := range op.CandidateFiles {
		var candTarget resolvedTarget
		if i == 0 && rawCand == op.FilePath {
			candTarget = primary
		} else {
			t, err := wt.resolveSinglePath(rawCand, true)
			if err != nil {
				continue
			}
			candTarget = t
		}
		vState, _ := wt.currentVirtual(candTarget.absPath)
		if !candTarget.diskState.Exists && !vState.Exists {
			continue
		}
		score, method := wt.probeTargetMatches(candTarget, op)
		if method == MethodAlreadyApplied || score >= minYellowScore {
			strong = append(strong, scoredCandidate{target: candTarget, score: score, method: method, idx: i})
			continue
		}
		if score >= minFuzzyScore && (bestFuzzy == nil || score > bestFuzzy.score) {
			sc := scoredCandidate{target: candTarget, score: score, method: method, idx: i}
			bestFuzzy = &sc
		}
	}

	if len(strong) == 1 {
		chosen := strong[0].target
		if strong[0].idx > 0 {
			chosen.warnings = append(chosen.warnings, fmt.Sprintf("Resolved from multi-file header to '%s'.", chosen.relPath))
		}
		return chosen
	}
	if len(strong) > 1 {
		best := strong[0]
		rels := make([]string, 0, len(strong))
		for _, s := range strong {
			rels = append(rels, s.target.relPath)
			if s.score > best.score {
				best = s
			}
		}
		chosen := best.target
		chosen.warnings = append(chosen.warnings,
			fmt.Sprintf("Matched in multiple header files (%s); verify target '%s'.", strings.Join(rels, ", "), chosen.relPath))
		return chosen
	}
	if bestFuzzy != nil {
		chosen := bestFuzzy.target
		if bestFuzzy.idx > 0 {
			chosen.warnings = append(chosen.warnings, fmt.Sprintf("Resolved from multi-file header to '%s'.", chosen.relPath))
		}
		return chosen
	}
	return primary
}

func (wt *workspaceTracker) resolvePathlessTarget(op ParsedOp) (resolvedTarget, bool) {
	if op.Kind == OpWriteFile || op.Kind == OpDeleteFile {
		return resolvedTarget{}, false
	}
	normFind := strings.TrimSpace(fsutil.NormalizeText(op.Find))
	if normFind == "" || (!strings.Contains(normFind, "\n") && len(tokenize(normFind)) < minPathlessTokens) {
		return resolvedTarget{}, false
	}

	idx := wt.ensureIndex()
	var preferred, fallback []string
	lang := strings.ToLower(strings.TrimSpace(op.Language))
	hasLangFilter := lang != "" && lang != langPlaintext
	for _, rel := range idx.allRelPaths {
		if hasLangFilter && DetectLanguage(rel, "") == lang {
			preferred = append(preferred, rel)
		} else {
			fallback = append(fallback, rel)
		}
	}

	probeGroup := func(rels []string) []resolvedTarget {
		var matched []resolvedTarget
		for _, relPosix := range rels {
			absPath, cleanRel, pathErr := resolveSafeProjectPath(wt.root, relPosix)
			if pathErr != nil {
				continue
			}
			info, statErr := os.Stat(absPath)
			if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxPathlessProbeBytes {
				continue
			}
			raw, readErr := os.ReadFile(absPath)
			if readErr != nil || fsutil.IsBinaryBytes(raw) {
				continue
			}
			probeText := fsutil.NormalizeText(string(raw))
			if wt.virtualModified[absPath] {
				if vState, err := wt.currentVirtual(absPath); err == nil && vState.Exists {
					probeText = vState.Text
				}
			}
			cands, score, method, _ := LocateMatches(probeText, op)
			if method == MethodAlreadyApplied || (len(cands) > 0 && score >= tokenFormatScore) {
				diskState, _ := wt.loadDisk(absPath)
				matched = append(matched, resolvedTarget{
					absPath:          absPath,
					relPath:          cleanRel,
					diskState:        diskState,
					inferredPathless: true,
				})
			}
		}
		return matched
	}

	matched := probeGroup(preferred)
	if len(matched) == 0 && len(fallback) > 0 {
		matched = probeGroup(fallback)
	}
	if len(matched) == 1 {
		res := matched[0]
		res.warnings = append(res.warnings, fmt.Sprintf("No file header found; inferred target '%s' from matching code.", res.relPath))
		return res, true
	}
	if len(matched) > 1 {
		rels := make([]string, 0, len(matched))
		for _, m := range matched {
			rels = append(rels, m.relPath)
		}
		return resolvedTarget{ambiguousMatches: rels}, false
	}
	return resolvedTarget{}, false
}

func (wt *workspaceTracker) advanceVirtual(absPath string, analyzed AnalyzedOp) {
	if analyzed.Blocked || absPath == "" {
		return
	}
	switch analyzed.Kind {
	case OpDeleteFile:
		if !analyzed.CanApply {
			return
		}
		wt.virtualFiles[absPath] = diskFileState{Exists: false}
		wt.virtualModified[absPath] = true
		wt.virtualAuthors[absPath] = append(wt.virtualAuthors[absPath], analyzed.ID)
	case OpWriteFile:
		if !analyzed.CanApply {
			return
		}
		wt.virtualFiles[absPath] = diskFileState{Text: fsutil.NormalizeText(analyzed.Replace), Exists: true}
		wt.virtualModified[absPath] = true
		wt.virtualAuthors[absPath] = append(wt.virtualAuthors[absPath], analyzed.ID)
	default:
		if !analyzed.CanApply || len(analyzed.Candidates) == 0 {
			return
		}
		vState, err := wt.currentVirtual(absPath)
		if err != nil || !vState.Exists {
			return
		}
		opToApply := analyzed
		if len(analyzed.DependsOn) == 0 && wt.virtualModified[absPath] {
			cands, score, method, _ := LocateMatches(vState.Text, parsedOpFromAnalyzed(analyzed))
			if method == MethodAlreadyApplied || len(cands) == 0 || score < minYellowScore {
				return
			}
			opToApply.Candidates = cands
			opToApply.SelectedIdx = 0
		}
		nextText := patchTextWithOp(vState.Text, opToApply)
		wt.virtualFiles[absPath] = diskFileState{Text: nextText, Exists: true}
		wt.virtualModified[absPath] = true
		wt.virtualAuthors[absPath] = append(wt.virtualAuthors[absPath], analyzed.ID)
	}
}

func parsedOpFromAnalyzed(op AnalyzedOp) ParsedOp {
	return ParsedOp{
		Index:      op.Index,
		FilePath:   op.FilePath,
		Language:   op.Language,
		Kind:       op.Kind,
		Find:       op.Find,
		Replace:    op.Replace,
		HasElision: op.HasElision,
	}
}

func patchTextWithOp(text string, op AnalyzedOp) string {
	type replacement struct {
		start int
		end   int
		text  string
	}
	var reps []replacement
	if op.Kind == OpReplaceAll {
		for _, cand := range op.Candidates {
			reps = append(reps, replacement{start: cand.StartByte, end: cand.EndByte, text: cand.ReplaceText})
		}
	} else if len(op.Candidates) > 0 {
		selIdx := op.SelectedIdx
		if selIdx < 0 || selIdx >= len(op.Candidates) {
			selIdx = 0
		}
		cand := op.Candidates[selIdx]
		reps = append(reps, replacement{start: cand.StartByte, end: cand.EndByte, text: cand.ReplaceText})
	}
	sort.Slice(reps, func(i, j int) bool {
		if reps[i].start != reps[j].start {
			return reps[i].start > reps[j].start
		}
		return reps[i].end > reps[j].end
	})
	for i := 1; i < len(reps); i++ {
		if reps[i].end > reps[i-1].start || reps[i].start == reps[i-1].start {
			return text
		}
	}
	out := text
	for _, r := range reps {
		if r.start < 0 || r.end > len(out) || r.start > r.end {
			continue
		}
		out = out[:r.start] + r.text + out[r.end:]
	}
	return out
}

func applyMatchResults(analyzed *AnalyzedOp, op ParsedOp, cands []MatchCandidate, bestScore int, method MatchMethod, reason string, forceYellow bool) {
	analyzed.Score = bestScore
	analyzed.Method = method
	analyzed.Reason = reason
	analyzed.Candidates = cands

	switch {
	case method == MethodAlreadyApplied:
		analyzed.Tier = TierBlue
		analyzed.CanApply = false
	case len(cands) == 0:
		analyzed.Tier = TierRed
		analyzed.Blocked = true
	case len(cands) == 1:
		if bestScore >= exactMatchScore && !forceYellow {
			analyzed.Tier = TierGreen
		} else if bestScore >= minYellowScore || (bestScore >= exactMatchScore && forceYellow) {
			analyzed.Tier = TierYellow
		} else {
			analyzed.Tier = TierRed
		}
		analyzed.CanApply = true
	default:
		if bestScore < minYellowScore {
			analyzed.Tier = TierRed
		} else {
			analyzed.Tier = TierYellow
		}
		analyzed.CanApply = true
		if op.Kind == OpReplaceAll {
			analyzed.Reason = fmt.Sprintf("%d occurrences will be replaced.", len(cands))
		} else if method == MethodFuzzy {
			analyzed.Reason = fmt.Sprintf("%d fuzzy matches found — pick target line.", len(cands))
		} else {
			analyzed.Reason = fmt.Sprintf("%d occurrences found — pick target line.", len(cands))
		}
	}
}

func analyzePatchOp(wt *workspaceTracker, op ParsedOp, target resolvedTarget, analyzed *AnalyzedOp) {
	hasVirtual := wt.virtualModified[target.absPath]
	vState, _ := wt.currentVirtual(target.absPath)
	if !target.diskState.Exists && (!hasVirtual || !vState.Exists) {
		analyzed.Tier = TierRed
		analyzed.Blocked = true
		analyzed.Reason = missingFileReason(target.relPath, target.ambiguousMatches)
		return
	}

	var diskCands []MatchCandidate
	diskScore := 0
	diskMethod := MethodNone
	diskReason := ""
	if target.diskState.Exists {
		diskCands, diskScore, diskMethod, diskReason = LocateMatches(target.diskState.Text, op)
	}

	needVirtualFallback := hasVirtual && vState.Exists && (!target.diskState.Exists ||
		(diskMethod != MethodAlreadyApplied && (len(diskCands) == 0 || diskScore < minYellowScore)))

	if needVirtualFallback {
		vCands, vScore, vMethod, vReason := LocateMatches(vState.Text, op)
		if vMethod == MethodAlreadyApplied || (len(vCands) > 0 && vScore >= minYellowScore) || (!target.diskState.Exists && len(vCands) > 0) {
			authors := wt.virtualAuthors[target.absPath]
			analyzed.DependsOn = append([]string(nil), authors...)
			if vMethod == MethodAlreadyApplied {
				applyMatchResults(analyzed, op, vCands, vScore, vMethod, "Already applied after earlier edit in this message.", true)
				return
			}
			depLabel := strings.Join(authors, ", ")
			analyzed.Warnings = appendUniqueWarning(analyzed.Warnings,
				fmt.Sprintf("Depends on earlier edit (%s) in this file; apply together or apply %s first.", depLabel, authors[0]))
			applyMatchResults(analyzed, op, vCands, vScore, vMethod, vReason, true)
			return
		}
	}

	if !target.diskState.Exists {
		analyzed.Tier = TierRed
		analyzed.Blocked = true
		analyzed.Reason = missingFileReason(target.relPath, target.ambiguousMatches)
		return
	}

	forceYellow := target.resolvedByBasename || target.inferredPathless
	applyMatchResults(analyzed, op, diskCands, diskScore, diskMethod, diskReason, forceYellow)

	if hasVirtual && vState.Exists && analyzed.CanApply {
		_, vScore, vMethod, _ := LocateMatches(vState.Text, op)
		if vMethod == MethodAlreadyApplied {
			analyzed.Warnings = appendUniqueWarning(analyzed.Warnings, "Note: this change already appears in an earlier edit to this file.")
		} else if vScore < diskScore && vScore < minYellowScore {
			analyzed.Warnings = appendUniqueWarning(analyzed.Warnings, "Note: target code is changed or removed by an earlier edit in this file.")
		}
	}
}

// AnalyzeWorkspaceForScope analyzes parsed edits for a specific undo/redo scope.
func AnalyzeWorkspaceForScope(root string, rawOps []ParsedOp, scope string) (AnalyzeResult, error) {
	hasUndo, hasRedo := scopeUndoRedoFlags(scope)
	res := AnalyzeResult{
		Root:    root,
		Editor:  config.Editor(),
		HasUndo: hasUndo,
		HasRedo: hasRedo,
	}

	tracker := newWorkspaceTracker(root)

	for i, op := range rawOps {
		id := fmt.Sprintf("op-%d", i+1)
		analyzed := AnalyzedOp{
			ID:          id,
			Index:       i + 1,
			Language:    op.Language,
			Kind:        op.Kind,
			Find:        op.Find,
			Replace:     op.Replace,
			RawMarkdown: op.RawMarkdown,
			HasElision:  op.HasElision,
			Warnings:    append([]string(nil), op.Warnings...),
		}

		if op.ParseError != "" {
			analyzed.FilePath = op.FilePath
			analyzed.Tier = TierRed
			analyzed.Blocked = true
			analyzed.Reason = op.ParseError
			res.Operations = append(res.Operations, analyzed)
			continue
		}

		if op.HasElision {
			analyzed.FilePath = op.FilePath
			analyzed.Tier = TierRed
			analyzed.Blocked = true
			analyzed.Reason = "AI code contains truncation placeholder (... existing code ...)."
			res.Operations = append(res.Operations, analyzed)
			continue
		}

		var target resolvedTarget
		if strings.TrimSpace(op.FilePath) == "" {
			inferred, ok := tracker.resolvePathlessTarget(op)
			if !ok {
				analyzed.FilePath = op.FilePath
				analyzed.Tier = TierRed
				analyzed.Blocked = true
				if len(inferred.ambiguousMatches) > 1 {
					limit := minInt(len(inferred.ambiguousMatches), maxBasenameSuggestions)
					analyzed.Reason = fmt.Sprintf("No file header found; snippet matches %d files: %s.",
						len(inferred.ambiguousMatches), strings.Join(inferred.ambiguousMatches[:limit], ", "))
				} else {
					analyzed.Reason = "target file path is empty"
				}
				res.Operations = append(res.Operations, analyzed)
				continue
			}
			target = inferred
		} else {
			var err error
			target, err = tracker.resolveSinglePath(op.FilePath, op.Kind != OpWriteFile)
			if err != nil {
				analyzed.FilePath = op.FilePath
				analyzed.Tier = TierRed
				analyzed.Blocked = true
				analyzed.Reason = err.Error()
				res.Operations = append(res.Operations, analyzed)
				continue
			}
			target = tracker.resolveMultiCandidateTarget(op, target)
		}

		analyzed.FilePath = target.relPath
		analyzed.AbsPath = target.absPath
		analyzed.FileExists = target.diskState.Exists
		for _, w := range target.warnings {
			analyzed.Warnings = appendUniqueWarning(analyzed.Warnings, w)
		}

		switch op.Kind {
		case OpDeleteFile:
			analyzed.Method = MethodDeleteFile
			if !target.diskState.Exists {
				analyzed.Tier = TierRed
				analyzed.Blocked = true
				analyzed.Reason = missingFileReason(target.relPath, target.ambiguousMatches)
			} else {
				analyzed.Tier = TierYellow
				analyzed.Score = exactMatchScore
				analyzed.CanApply = true
				analyzed.Reason = "File will be deleted."
			}

		case OpWriteFile:
			fileText := target.diskState.Text
			normReplace := fsutil.NormalizeText(op.Replace)
			diffReplace := op.Replace
			if !target.diskState.Exists {
				analyzed.Method = MethodNewFile
				analyzed.Tier = TierGreen
				analyzed.Score = exactMatchScore
				analyzed.CanApply = true
				analyzed.Reason = "Create new file."
			} else if textMatchesIgnoringSingleEOFNewline(fileText, normReplace) {
				analyzed.Method = MethodAlreadyApplied
				analyzed.Tier = TierBlue
				analyzed.Score = exactMatchScore
				analyzed.CanApply = false
				analyzed.Reason = "File already matches target content."
				diffReplace = fileText
			} else {
				analyzed.Method = MethodFullFile
				analyzed.Tier = TierYellow
				analyzed.Score = exactMatchScore
				analyzed.CanApply = true
				analyzed.Reason = "Overwrite entire existing file."
				normReplace := fsutil.NormalizeText(op.Replace)
				if len(fileText) >= minShrinkWarnBytes && len(normReplace) < len(fileText)/2 {
					analyzed.Warnings = append(analyzed.Warnings,
						fmt.Sprintf("Full-file overwrite reduces file from %d to %d bytes; verify no code was truncated.", len(fileText), len(normReplace)))
				}
			}
			analyzed.Candidates = []MatchCandidate{{
				StartByte:   0,
				EndByte:     len(fileText),
				StartLine:   1,
				EndLine:     maxInt(1, strings.Count(fileText, "\n")+1),
				Score:       exactMatchScore,
				Method:      analyzed.Method,
				MatchedText: fileText,
				ReplaceText: diffReplace,
				Diff:        BuildUnifiedDiff(fileText, diffReplace, 1),
			}}

		default:
			analyzePatchOp(tracker, op, target, &analyzed)
		}

		tracker.advanceVirtual(target.absPath, analyzed)
		res.Operations = append(res.Operations, analyzed)
	}

	detectBatchOverlaps(res.Operations)

	for _, op := range res.Operations {
		res.Summary.Total++
		switch op.Tier {
		case TierGreen:
			res.Summary.Green++
		case TierYellow:
			res.Summary.Yellow++
		case TierBlue:
			res.Summary.Blue++
		case TierRed:
			res.Summary.Red++
		}
	}
	return res, nil
}

// ApplySelected applies confirmed edits under web and global undo scopes.
func ApplySelected(root string, rawOps []ParsedOp, selectedIDs map[string]int) (appliedIDs []string, err error) {
	return ApplySelectedWithScope(root, rawOps, selectedIDs, ScopeWeb)
}

// ApplySelectedWithScope applies confirmed edits and records undo history in scope and global.
func ApplySelectedWithScope(root string, rawOps []ParsedOp, selectedIDs map[string]int, scope string) (appliedIDs []string, err error) {
	normScope := normalizeScope(scope)
	analysis, err := AnalyzeWorkspaceForScope(root, rawOps, normScope)
	if err != nil {
		return nil, fmt.Errorf("analyzing workspace: %w", err)
	}

	var toApply []AnalyzedOp
	affectedPaths := make(map[string]bool)

	for _, op := range analysis.Operations {
		candIdx, isSelected := selectedIDs[op.ID]
		if !isSelected || op.Blocked || !op.CanApply {
			continue
		}
		if candIdx >= 0 && candIdx < len(op.Candidates) {
			op.SelectedIdx = candIdx
		}
		toApply = append(toApply, op)
		affectedPaths[op.AbsPath] = true
	}

	if len(toApply) == 0 {
		return nil, nil
	}

	selectedSet := make(map[string]bool, len(toApply))
	for _, op := range toApply {
		selectedSet[op.ID] = true
	}
	for _, op := range toApply {
		for _, depID := range op.DependsOn {
			if !selectedSet[depID] {
				return nil, fmt.Errorf("cannot apply %s (%s) without earlier edit %s; apply them together or apply %s first",
					op.ID, op.FilePath, depID, depID)
			}
		}
	}

	fileGroups := make(map[string][]AnalyzedOp)
	var groupOrder []string
	for _, op := range toApply {
		if _, seen := fileGroups[op.AbsPath]; !seen {
			groupOrder = append(groupOrder, op.AbsPath)
		}
		fileGroups[op.AbsPath] = append(fileGroups[op.AbsPath], op)
	}

	// Validate and compute all file mutations in memory before writing to disk.
	mutations := make([]fileMutation, 0, len(groupOrder))
	for _, absPath := range groupOrder {
		mut, prepErr := prepareFileMutation(absPath, fileGroups[absPath])
		if prepErr != nil {
			return nil, fmt.Errorf("patching %s: %w", absPath, prepErr)
		}
		mutations = append(mutations, mut)
	}

	snapshots, err := captureBeforeSnapshots(root, affectedPaths)
	if err != nil {
		return nil, fmt.Errorf("capturing undo snapshot: %w", err)
	}

	if writeErr := commitFileMutations(mutations); writeErr != nil {
		rollbackBeforeSnapshots(snapshots)
		return nil, writeErr
	}
	for _, mut := range mutations {
		appliedIDs = append(appliedIDs, mut.opIDs...)
	}

	if capErr := captureAfterSnapshots(snapshots); capErr != nil {
		return appliedIDs, fmt.Errorf("capturing redo snapshot: %w", capErr)
	}

	stepID := generateStepID()
	if normScope != ScopeGlobal {
		if err := recordStepInScope(normScope, root, stepID, appliedIDs, snapshots); err != nil {
			return appliedIDs, fmt.Errorf("saving %s undo history: %w", normScope, err)
		}
	}
	if err := recordStepInScope(ScopeGlobal, root, stepID, appliedIDs, snapshots); err != nil {
		return appliedIDs, fmt.Errorf("saving global undo history: %w", err)
	}

	return appliedIDs, nil
}

func buildWorkspaceIndex(root string) *workspaceIndex {
	resolvedRoot := paths.ResolveAbs(root)
	idx := &workspaceIndex{
		byBasename: make(map[string][]string),
	}
	count := 0
	_ = filepath.WalkDir(resolvedRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != resolvedRoot && indexSkipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(resolvedRoot, p)
		if relErr != nil {
			return nil
		}
		relPosix := filepath.ToSlash(rel)
		if isProtectedTarget(name, relPosix) {
			return nil
		}
		idx.byBasename[name] = append(idx.byBasename[name], relPosix)
		idx.allRelPaths = append(idx.allRelPaths, relPosix)
		count++
		if count >= maxWorkspaceScanFiles {
			return fs.SkipAll
		}
		return nil
	})
	return idx
}

func missingFileReason(relPath string, ambiguous []string) string {
	if len(ambiguous) > 1 {
		limit := minInt(len(ambiguous), maxBasenameSuggestions)
		return fmt.Sprintf("File '%s' not found. Matching files: %s.", relPath, strings.Join(ambiguous[:limit], ", "))
	}
	return fmt.Sprintf("File '%s' not found.", relPath)
}

func textMatchesIgnoringSingleEOFNewline(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	return strings.TrimSuffix(a, "\n") == strings.TrimSuffix(b, "\n")
}

func spansOverlap(a, b MatchCandidate) bool {
	if a.StartByte == a.EndByte && b.StartByte == b.EndByte {
		return a.StartByte == b.StartByte
	}
	return a.StartByte <= b.EndByte && b.StartByte <= a.EndByte
}

func detectBatchOverlaps(ops []AnalyzedOp) {
	byFile := make(map[string][]int)
	for i := range ops {
		if !ops[i].CanApply || ops[i].Blocked || ops[i].AbsPath == "" || len(ops[i].Candidates) == 0 {
			continue
		}
		if ops[i].Kind == OpWriteFile || ops[i].Kind == OpDeleteFile || len(ops[i].DependsOn) > 0 {
			continue
		}
		byFile[ops[i].AbsPath] = append(byFile[ops[i].AbsPath], i)
	}
	for _, indices := range byFile {
		if len(indices) < 2 {
			continue
		}
		for a := 0; a < len(indices); a++ {
			ia := indices[a]
			ca := ops[ia].Candidates[0]
			for b := a + 1; b < len(indices); b++ {
				ib := indices[b]
				cb := ops[ib].Candidates[0]
				if spansOverlap(ca, cb) {
					msg := "Overlaps with another edit in this file; apply one at a time."
					ops[ia].Warnings = appendUniqueWarning(ops[ia].Warnings, msg)
					ops[ib].Warnings = appendUniqueWarning(ops[ib].Warnings, msg)
				}
			}
		}
	}
}

func appendUniqueWarning(warnings []string, msg string) []string {
	for _, w := range warnings {
		if w == msg {
			return warnings
		}
	}
	return append(warnings, msg)
}

func detectFileFormatting(data []byte) (hasBOM bool, isCRLF bool) {
	hasBOM = bytes.HasPrefix(data, []byte(utf8BOM))
	raw := strings.TrimPrefix(string(data), utf8BOM)
	if strings.Contains(raw, "\r\n") && !strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), "\n") {
		isCRLF = true
	}
	return hasBOM, isCRLF
}

func restoreFileFormatting(content string, hasBOM, isCRLF bool) string {
	out := fsutil.NormalizeText(content)
	if isCRLF {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if hasBOM {
		out = utf8BOM + out
	}
	return out
}

func opIDsForOps(ops []AnalyzedOp) []string {
	ids := make([]string, 0, len(ops))
	for _, op := range ops {
		ids = append(ids, op.ID)
	}
	return ids
}

func prepareSequentialFileMutation(absPath string, ops []AnalyzedOp, fileMode os.FileMode) (fileMutation, error) {
	var hasBOM, isCRLF, exists bool
	var currentText string

	if orig, readErr := os.ReadFile(absPath); readErr == nil {
		hasBOM, isCRLF = detectFileFormatting(orig)
		currentText = fsutil.NormalizeText(string(orig))
		exists = true
	} else if !os.IsNotExist(readErr) {
		return fileMutation{}, readErr
	}

	isMutated := false
	for _, op := range ops {
		switch op.Kind {
		case OpDeleteFile:
			exists = false
			currentText = ""
			isMutated = true
		case OpWriteFile:
			currentText = fsutil.NormalizeText(op.Replace)
			exists = true
			isMutated = true
		default:
			if !exists {
				return fileMutation{}, fmt.Errorf("cannot patch missing file %s", filepath.Base(absPath))
			}
			opToApply := op
			if isMutated || len(op.DependsOn) > 0 {
				cands, score, method, reason := LocateMatches(currentText, parsedOpFromAnalyzed(op))
				if method == MethodAlreadyApplied {
					continue
				}
				if len(cands) == 0 {
					return fileMutation{}, fmt.Errorf("applying %s on updated %s: %s", op.ID, filepath.Base(absPath), reason)
				}
				if score < minYellowScore && op.Tier != TierRed {
					return fileMutation{}, fmt.Errorf("low-confidence match for %s on updated %s (%d%%)", op.ID, filepath.Base(absPath), score)
				}
				opToApply.Candidates = cands
				if opToApply.SelectedIdx < 0 || opToApply.SelectedIdx >= len(cands) {
					opToApply.SelectedIdx = 0
				}
			}
			currentText = patchTextWithOp(currentText, opToApply)
			isMutated = true
		}
	}

	if !exists {
		return fileMutation{
			absPath:      absPath,
			shouldDelete: true,
			opIDs:        opIDsForOps(ops),
		}, nil
	}
	return fileMutation{
		absPath: absPath,
		content: []byte(restoreFileFormatting(currentText, hasBOM, isCRLF)),
		mode:    fileMode,
		opIDs:   opIDsForOps(ops),
	}, nil
}

func prepareFileMutation(absPath string, ops []AnalyzedOp) (fileMutation, error) {
	fileMode := os.FileMode(0o644)
	if info, statErr := os.Stat(absPath); statErr == nil {
		fileMode = info.Mode().Perm()
	}

	for _, op := range ops {
		if op.Kind == OpDeleteFile || op.Kind == OpWriteFile || len(op.DependsOn) > 0 {
			return prepareSequentialFileMutation(absPath, ops, fileMode)
		}
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return fileMutation{}, err
	}
	hasBOM, isCRLF := detectFileFormatting(data)
	content := fsutil.NormalizeText(string(data))

	type replacement struct {
		start int
		end   int
		text  string
	}
	var reps []replacement

	for _, op := range ops {
		if len(op.Candidates) == 0 {
			continue
		}
		if op.Kind == OpReplaceAll {
			for _, cand := range op.Candidates {
				reps = append(reps, replacement{start: cand.StartByte, end: cand.EndByte, text: cand.ReplaceText})
			}
			continue
		}
		selIdx := op.SelectedIdx
		if selIdx < 0 || selIdx >= len(op.Candidates) {
			selIdx = 0
		}
		cand := op.Candidates[selIdx]
		reps = append(reps, replacement{start: cand.StartByte, end: cand.EndByte, text: cand.ReplaceText})
	}

	sort.Slice(reps, func(i, j int) bool {
		if reps[i].start != reps[j].start {
			return reps[i].start > reps[j].start
		}
		return reps[i].end > reps[j].end
	})

	for i := 1; i < len(reps); i++ {
		if reps[i].end > reps[i-1].start || reps[i].start == reps[i-1].start {
			return fileMutation{}, fmt.Errorf("overlapping edits detected in %s", filepath.Base(absPath))
		}
	}

	for _, r := range reps {
		if r.start < 0 || r.end > len(content) || r.start > r.end {
			continue
		}
		content = content[:r.start] + r.text + content[r.end:]
	}

	return fileMutation{
		absPath: absPath,
		content: []byte(restoreFileFormatting(content, hasBOM, isCRLF)),
		mode:    fileMode,
		opIDs:   opIDsForOps(ops),
	}, nil
}

func commitFileMutations(mutations []fileMutation) error {
	for _, mut := range mutations {
		if mut.shouldDelete {
			if rmErr := os.Remove(mut.absPath); rmErr != nil && !os.IsNotExist(rmErr) {
				return fmt.Errorf("removing %s: %w", mut.absPath, rmErr)
			}
			continue
		}
		if err := fsutil.WriteFileWithDir(mut.absPath, mut.content, mut.mode); err != nil {
			return fmt.Errorf("writing %s: %w", mut.absPath, err)
		}
	}
	return nil
}

func rollbackBeforeSnapshots(snaps []*undoFileSnapshot) {
	for _, snap := range snaps {
		if !snap.BeforeExist {
			_ = os.Remove(snap.AbsPath)
			continue
		}
		mode := snap.BeforeMode
		if mode == 0 {
			mode = 0o644
		}
		_ = fsutil.WriteFileWithDir(snap.AbsPath, snap.BeforeBytes, mode)
		_ = os.Chmod(snap.AbsPath, mode)
	}
}

func captureBeforeSnapshots(root string, affected map[string]bool) ([]*undoFileSnapshot, error) {
	resolvedRoot := paths.ResolveAbs(root)
	var snaps []*undoFileSnapshot
	for abs := range affected {
		rel, err := filepath.Rel(resolvedRoot, abs)
		if err != nil {
			continue
		}
		relPosix := filepath.ToSlash(rel)
		snap := &undoFileSnapshot{
			AbsPath:  abs,
			RelPosix: relPosix,
		}
		data, err := os.ReadFile(abs)
		if err == nil {
			snap.BeforeExist = true
			snap.BeforeBytes = data
			if info, statErr := os.Stat(abs); statErr == nil {
				snap.BeforeMode = info.Mode().Perm()
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("reading %s: %w", relPosix, err)
		}
		snaps = append(snaps, snap)
	}
	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].RelPosix < snaps[j].RelPosix
	})
	return snaps, nil
}

func captureAfterSnapshots(snaps []*undoFileSnapshot) error {
	for _, snap := range snaps {
		data, err := os.ReadFile(snap.AbsPath)
		if err == nil {
			snap.AfterExist = true
			snap.AfterBytes = data
			if info, statErr := os.Stat(snap.AbsPath); statErr == nil {
				snap.AfterMode = info.Mode().Perm()
			}
		} else if os.IsNotExist(err) {
			snap.AfterExist = false
			snap.AfterBytes = nil
			snap.AfterMode = 0
		} else {
			return fmt.Errorf("reading %s: %w", snap.RelPosix, err)
		}
	}
	return nil
}

func writeSnapshotFile(baseDir, relPosix string, data []byte) error {
	return fsutil.WriteFileWithDir(filepath.Join(baseDir, filepath.FromSlash(relPosix)), data, 0o644)
}

func recordStepInScope(scope, root, stepID string, appliedIDs []string, snaps []*undoFileSnapshot) error {
	scopeDir, err := scopeDirPath(scope)
	if err != nil {
		return err
	}
	idx := loadScopeIndex(scopeDir)

	// New apply invalidates redo branch.
	for _, redoID := range idx.Redo {
		_ = os.RemoveAll(filepath.Join(scopeDir, undoStepsDir, redoID))
	}
	idx.Redo = nil

	stepDir := filepath.Join(scopeDir, undoStepsDir, stepID)
	beforeRoot := filepath.Join(stepDir, undoBeforeDir)
	afterRoot := filepath.Join(stepDir, undoAfterDir)

	records := make([]undoFileRecord, 0, len(snaps))
	for _, snap := range snaps {
		if snap.BeforeExist {
			if err := writeSnapshotFile(beforeRoot, snap.RelPosix, snap.BeforeBytes); err != nil {
				return err
			}
		}
		if snap.AfterExist {
			if err := writeSnapshotFile(afterRoot, snap.RelPosix, snap.AfterBytes); err != nil {
				return err
			}
		}
		records = append(records, undoFileRecord{
			RelPosix:    snap.RelPosix,
			BeforeExist: snap.BeforeExist,
			AfterExist:  snap.AfterExist,
			BeforeMode:  snap.BeforeMode,
			AfterMode:   snap.AfterMode,
		})
	}

	meta := undoStepMeta{
		ID:         stepID,
		Root:       paths.ResolveAbs(root),
		AppliedIDs: append([]string(nil), appliedIDs...),
		Files:      records,
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encoding undo step metadata: %w", err)
	}
	if err := fsutil.WritePrivateFile(filepath.Join(stepDir, undoMetaFile), metaBytes); err != nil {
		return err
	}

	idx.Undo = append(idx.Undo, stepID)
	for len(idx.Undo) > maxUndoSteps {
		oldest := idx.Undo[0]
		idx.Undo = idx.Undo[1:]
		_ = os.RemoveAll(filepath.Join(scopeDir, undoStepsDir, oldest))
	}

	return saveScopeIndex(scopeDir, idx)
}

func resolveRestoreRoot(metaRoot, fallbackRoot string) string {
	if metaRoot != "" && retasign.ReadSignatureID(metaRoot) != "" {
		return metaRoot
	}
	return fallbackRoot
}

func restoreStepSnapshots(stepDir, targetRoot string, files []undoFileRecord, isUndo bool) (int, error) {
	var errs []error
	restoredCount := 0
	for _, rec := range files {
		targetAbs, _, pathErr := resolveSafeProjectPath(targetRoot, rec.RelPosix)
		if pathErr != nil {
			errs = append(errs, pathErr)
			continue
		}

		shouldExist := rec.AfterExist
		subDir := undoAfterDir
		if isUndo {
			shouldExist = rec.BeforeExist
			subDir = undoBeforeDir
		}

		if !shouldExist {
			if rmErr := os.Remove(targetAbs); rmErr != nil && !os.IsNotExist(rmErr) {
				errs = append(errs, fmt.Errorf("removing %s: %w", rec.RelPosix, rmErr))
				continue
			}
			restoredCount++
			continue
		}

		srcPath := filepath.Join(stepDir, subDir, filepath.FromSlash(rec.RelPosix))
		data, readErr := os.ReadFile(srcPath)
		if readErr != nil {
			errs = append(errs, fmt.Errorf("reading snapshot %s: %w", rec.RelPosix, readErr))
			continue
		}
		if mkErr := os.MkdirAll(filepath.Dir(targetAbs), 0o755); mkErr != nil {
			errs = append(errs, fmt.Errorf("creating dir for %s: %w", rec.RelPosix, mkErr))
			continue
		}
		mode := rec.AfterMode
		if isUndo {
			mode = rec.BeforeMode
		}
		if mode == 0 {
			mode = 0o644
		}
		if wErr := os.WriteFile(targetAbs, data, mode); wErr != nil {
			errs = append(errs, fmt.Errorf("writing %s: %w", rec.RelPosix, wErr))
			continue
		}
		_ = os.Chmod(targetAbs, mode)
		restoredCount++
	}
	if len(errs) > 0 {
		return restoredCount, errors.Join(errs...)
	}
	return restoredCount, nil
}

func moveTopStepInScope(scope, stepID string, toRedo bool) {
	scopeDir, err := scopeDirPath(scope)
	if err != nil {
		return
	}
	idx := loadScopeIndex(scopeDir)
	if toRedo {
		if len(idx.Undo) > 0 && idx.Undo[len(idx.Undo)-1] == stepID {
			idx.Undo = idx.Undo[:len(idx.Undo)-1]
			idx.Redo = append(idx.Redo, stepID)
			_ = saveScopeIndex(scopeDir, idx)
		}
		return
	}
	if len(idx.Redo) > 0 && idx.Redo[len(idx.Redo)-1] == stepID {
		idx.Redo = idx.Redo[:len(idx.Redo)-1]
		idx.Undo = append(idx.Undo, stepID)
		_ = saveScopeIndex(scopeDir, idx)
	}
}

func transitionScopeStep(scope, fallbackRoot string, isUndo bool) (count int, stepIDs []string, err error) {
	normScope := normalizeScope(scope)
	scopeDir, err := scopeDirPath(normScope)
	if err != nil {
		return 0, nil, err
	}
	idx := loadScopeIndex(scopeDir)

	var targetID string
	if isUndo {
		if len(idx.Undo) == 0 {
			return 0, nil, fmt.Errorf("no undo history found")
		}
		targetID = idx.Undo[len(idx.Undo)-1]
	} else {
		if len(idx.Redo) == 0 {
			return 0, nil, fmt.Errorf("no redo history found")
		}
		targetID = idx.Redo[len(idx.Redo)-1]
	}

	stepDir := filepath.Join(scopeDir, undoStepsDir, targetID)
	metaBytes, err := os.ReadFile(filepath.Join(stepDir, undoMetaFile))
	if err != nil {
		return 0, nil, fmt.Errorf("reading undo metadata: %w", err)
	}
	var meta undoStepMeta
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		return 0, nil, fmt.Errorf("parsing undo metadata: %w", err)
	}

	targetRoot := resolveRestoreRoot(meta.Root, fallbackRoot)
	count, restoreErr := restoreStepSnapshots(stepDir, targetRoot, meta.Files, isUndo)
	if restoreErr != nil {
		return count, nil, restoreErr
	}

	if isUndo {
		idx.Undo = idx.Undo[:len(idx.Undo)-1]
		idx.Redo = append(idx.Redo, targetID)
	} else {
		idx.Redo = idx.Redo[:len(idx.Redo)-1]
		idx.Undo = append(idx.Undo, targetID)
	}
	if err := saveScopeIndex(scopeDir, idx); err != nil {
		return count, meta.AppliedIDs, err
	}

	if normScope == ScopeGlobal {
		moveTopStepInScope(ScopeWeb, targetID, isUndo)
		moveTopStepInScope(ScopeHUD, targetID, isUndo)
	} else {
		moveTopStepInScope(ScopeGlobal, targetID, isUndo)
	}
	return count, meta.AppliedIDs, nil
}

// UndoScope reverts latest step in the given scope.
func UndoScope(scope, fallbackRoot string) (restoredCount int, undoneIDs []string, err error) {
	return transitionScopeStep(scope, fallbackRoot, true)
}

// RedoScope reapplies latest undone step in the given scope.
func RedoScope(scope, fallbackRoot string) (reappliedCount int, redoneIDs []string, err error) {
	return transitionScopeStep(scope, fallbackRoot, false)
}

// UndoLatest reverts latest global apply step.
func UndoLatest(root string) (restoredCount int, err error) {
	count, _, err := UndoScope(ScopeGlobal, root)
	return count, err
}

// RedoLatest reapplies latest globally undone step.
func RedoLatest(root string) (reappliedCount int, err error) {
	count, _, err := RedoScope(ScopeGlobal, root)
	return count, err
}
