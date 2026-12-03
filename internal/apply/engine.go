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
	RelPosix    string `json:"rel_posix"`
	BeforeExist bool   `json:"before_exist"`
	AfterExist  bool   `json:"after_exist"`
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
	AfterExist  bool
	AfterBytes  []byte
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

func resolveExistingAncestor(absPath string) (string, error) {
	cur := absPath
	var tail []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return absPath, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func isProtectedTarget(base, relPosix string) bool {
	if protectedPaths[base] || strings.HasPrefix(relPosix, ".git/") {
		return true
	}
	if strings.HasPrefix(base, ".env.") && base != ".env.example" && base != ".env.sample" && base != ".env.template" {
		return true
	}
	return false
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
	resolvedTarget, symErr := resolveExistingAncestor(absPath)
	if symErr != nil {
		return "", "", fmt.Errorf("resolving path '%s': %w", rawPath, symErr)
	}

	relPath, err := filepath.Rel(resolvedRoot, resolvedTarget)
	if err != nil || strings.HasPrefix(relPath, "..") || relPath == "." {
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
	if err := os.MkdirAll(scopeDir, 0o755); err != nil {
		return fmt.Errorf("creating undo scope dir: %w", err)
	}
	encoded, err := json.Marshal(idx)
	if err != nil {
		return fmt.Errorf("encoding undo state: %w", err)
	}
	return os.WriteFile(filepath.Join(scopeDir, undoStateFile), encoded, 0o600)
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

// AnalyzeWorkspaceForScope analyzes parsed edits for a specific undo/redo scope.
func AnalyzeWorkspaceForScope(root string, rawOps []ParsedOp, scope string) (AnalyzeResult, error) {
	hasUndo, hasRedo := scopeUndoRedoFlags(scope)
	res := AnalyzeResult{
		Root:    root,
		Editor:  config.Editor(),
		HasUndo: hasUndo,
		HasRedo: hasRedo,
	}

	var basenameIndex map[string][]string
	virtualFiles := make(map[string]string)
	loadVirtual := func(abs string) (string, bool, error) {
		if content, ok := virtualFiles[abs]; ok {
			return content, true, nil
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			if os.IsNotExist(err) {
				return "", false, nil
			}
			return "", false, err
		}
		content := fsutil.NormalizeText(string(data))
		virtualFiles[abs] = content
		return content, true, nil
	}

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

		absPath, relPath, err := resolveSafeProjectPath(root, op.FilePath)
		if err != nil {
			analyzed.FilePath = op.FilePath
			analyzed.Tier = TierRed
			analyzed.Blocked = true
			analyzed.Reason = err.Error()
			res.Operations = append(res.Operations, analyzed)
			continue
		}

		analyzed.FilePath = relPath
		analyzed.AbsPath = absPath

		if op.ParseError != "" {
			analyzed.Tier = TierRed
			analyzed.Blocked = true
			analyzed.Reason = op.ParseError
			res.Operations = append(res.Operations, analyzed)
			continue
		}

		if op.HasElision {
			analyzed.Tier = TierRed
			analyzed.Blocked = true
			analyzed.Reason = "AI code contains truncation placeholder (... existing code ...)."
			res.Operations = append(res.Operations, analyzed)
			continue
		}

		fileText, exists, readErr := loadVirtual(absPath)
		if readErr != nil {
			analyzed.Tier = TierRed
			analyzed.Blocked = true
			analyzed.Reason = fmt.Sprintf("Reading file: %v", readErr)
			res.Operations = append(res.Operations, analyzed)
			continue
		}

		resolvedByBasename := false
		var ambiguousMatches []string
		if !exists && op.Kind != OpWriteFile && !strings.Contains(relPath, "/") {
			if basenameIndex == nil {
				basenameIndex = buildBasenameIndex(root)
			}
			matches := basenameIndex[filepath.Base(relPath)]
			if len(matches) == 1 {
				candAbs, candRel, candErr := resolveSafeProjectPath(root, matches[0])
				if candErr == nil {
					if candText, candExists, candReadErr := loadVirtual(candAbs); candReadErr == nil && candExists {
						absPath = candAbs
						relPath = candRel
						fileText = candText
						exists = true
						resolvedByBasename = true
						analyzed.AbsPath = absPath
						analyzed.FilePath = relPath
						analyzed.Warnings = append(analyzed.Warnings, fmt.Sprintf("Resolved filename '%s' to '%s'.", op.FilePath, relPath))
					}
				}
			} else if len(matches) > 1 {
				ambiguousMatches = matches
			}
		}

		analyzed.FileExists = exists

		switch op.Kind {
		case OpDeleteFile:
			analyzed.Method = MethodDeleteFile
			if !exists {
				analyzed.Tier = TierRed
				analyzed.Blocked = true
				analyzed.Reason = missingFileReason(relPath, ambiguousMatches)
			} else {
				analyzed.Tier = TierYellow
				analyzed.Score = exactMatchScore
				analyzed.CanApply = true
				analyzed.Reason = "File will be deleted."
			}

		case OpWriteFile:
			diffReplace := op.Replace
			if !exists {
				analyzed.Method = MethodNewFile
				analyzed.Tier = TierGreen
				analyzed.Score = exactMatchScore
				analyzed.CanApply = true
				analyzed.Reason = "Create new file."
			} else if fileText == fsutil.NormalizeText(op.Replace) {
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
			if !exists {
				analyzed.Tier = TierRed
				analyzed.Blocked = true
				analyzed.Reason = missingFileReason(relPath, ambiguousMatches)
				res.Operations = append(res.Operations, analyzed)
				continue
			}

			cands, bestScore, method, reason := LocateMatches(fileText, op)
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
				if bestScore >= exactMatchScore && !resolvedByBasename {
					analyzed.Tier = TierGreen
				} else if bestScore >= minYellowScore || (bestScore >= exactMatchScore && resolvedByBasename) {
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

	snapshots, err := captureBeforeSnapshots(root, affectedPaths)
	if err != nil {
		return nil, fmt.Errorf("capturing undo snapshot: %w", err)
	}

	fileGroups := make(map[string][]AnalyzedOp)
	var groupOrder []string
	for _, op := range toApply {
		if _, seen := fileGroups[op.AbsPath]; !seen {
			groupOrder = append(groupOrder, op.AbsPath)
		}
		fileGroups[op.AbsPath] = append(fileGroups[op.AbsPath], op)
	}

	for _, absPath := range groupOrder {
		ops := fileGroups[absPath]
		if err := applyFileOps(absPath, ops); err != nil {
			return appliedIDs, fmt.Errorf("patching %s: %w", absPath, err)
		}
		for _, op := range ops {
			appliedIDs = append(appliedIDs, op.ID)
		}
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

func buildBasenameIndex(root string) map[string][]string {
	resolvedRoot := paths.ResolveAbs(root)
	index := make(map[string][]string)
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
		index[name] = append(index[name], relPosix)
		count++
		if count >= maxWorkspaceScanFiles {
			return fs.SkipAll
		}
		return nil
	})
	return index
}

func missingFileReason(relPath string, ambiguous []string) string {
	if len(ambiguous) > 1 {
		limit := minInt(len(ambiguous), maxBasenameSuggestions)
		return fmt.Sprintf("File '%s' not found. Matching files: %s.", relPath, strings.Join(ambiguous[:limit], ", "))
	}
	return fmt.Sprintf("File '%s' not found.", relPath)
}

func detectBatchOverlaps(ops []AnalyzedOp) {
	byFile := make(map[string][]int)
	for i := range ops {
		if !ops[i].CanApply || ops[i].Blocked || ops[i].AbsPath == "" || len(ops[i].Candidates) == 0 {
			continue
		}
		if ops[i].Kind == OpWriteFile || ops[i].Kind == OpDeleteFile {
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
				if ca.StartByte < cb.EndByte && cb.StartByte < ca.EndByte {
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

func applyFileOps(absPath string, ops []AnalyzedOp) error {
	fileMode := os.FileMode(0o644)
	if info, statErr := os.Stat(absPath); statErr == nil {
		fileMode = info.Mode().Perm()
	}

	for _, op := range ops {
		if op.Kind == OpDeleteFile || op.Kind == OpWriteFile {
			if len(ops) > 1 {
				return fmt.Errorf("cannot combine %s with other edits on %s", op.Kind, filepath.Base(absPath))
			}
			if op.Kind == OpDeleteFile {
				return os.Remove(absPath)
			}
			if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
				return err
			}
			output := op.Replace
			if orig, readErr := os.ReadFile(absPath); readErr == nil {
				hasBOM, isCRLF := detectFileFormatting(orig)
				output = restoreFileFormatting(op.Replace, hasBOM, isCRLF)
			}
			return os.WriteFile(absPath, []byte(output), fileMode)
		}
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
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
			return fmt.Errorf("overlapping edits detected in %s", filepath.Base(absPath))
		}
	}

	for _, r := range reps {
		if r.start < 0 || r.end > len(content) || r.start > r.end {
			continue
		}
		content = content[:r.start] + r.text + content[r.end:]
	}

	return os.WriteFile(absPath, []byte(restoreFileFormatting(content, hasBOM, isCRLF)), fileMode)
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
		} else if os.IsNotExist(err) {
			snap.AfterExist = false
			snap.AfterBytes = nil
		} else {
			return fmt.Errorf("reading %s: %w", snap.RelPosix, err)
		}
	}
	return nil
}

func writeSnapshotFile(baseDir, relPosix string, data []byte) error {
	dst := filepath.Join(baseDir, filepath.FromSlash(relPosix))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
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
		})
	}

	meta := undoStepMeta{
		ID:         stepID,
		Root:       paths.ResolveAbs(root),
		AppliedIDs: append([]string(nil), appliedIDs...),
		Files:      records,
	}
	if err := os.MkdirAll(stepDir, 0o755); err != nil {
		return err
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encoding undo step metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stepDir, undoMetaFile), metaBytes, 0o600); err != nil {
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
		if wErr := os.WriteFile(targetAbs, data, 0o644); wErr != nil {
			errs = append(errs, fmt.Errorf("writing %s: %w", rec.RelPosix, wErr))
			continue
		}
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
