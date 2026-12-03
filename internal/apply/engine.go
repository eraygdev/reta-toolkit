package apply

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
)

const (
	undoSubDir       = "undo"
	latestUndoDir    = "latest"
	undoManifestFile = "manifest.txt"
	tokenByteLength  = 16
)

var protectedPaths = map[string]bool{
	".env":      true,
	".retasign": true,
	"go.sum":    true,
	".git":      true,
}

// GenerateSessionToken creates session token.
func GenerateSessionToken() (string, error) {
	b := make([]byte, tokenByteLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating session token: %w", err)
	}
	return hex.EncodeToString(b), nil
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

func hasUndoSnapshot() bool {
	cacheDir, err := paths.CacheDir()
	if err != nil {
		return false
	}
	manifestPath := filepath.Join(cacheDir, undoSubDir, latestUndoDir, undoManifestFile)
	info, err := os.Stat(manifestPath)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// AnalyzeWorkspace analyzes parsed edits.
func AnalyzeWorkspace(root string, rawOps []ParsedOp) (AnalyzeResult, error) {
	res := AnalyzeResult{
		Root:    root,
		Editor:  config.Editor(),
		HasUndo: hasUndoSnapshot(),
	}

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
			ID:         id,
			Index:      i + 1,
			Language:   op.Language,
			Kind:       op.Kind,
			Find:       op.Find,
			Replace:    op.Replace,
			HasElision: op.HasElision,
			Warnings:   op.Warnings,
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
		analyzed.FileExists = exists

		switch op.Kind {
		case OpDeleteFile:
			analyzed.Method = MethodDeleteFile
			if !exists {
				analyzed.Tier = TierRed
				analyzed.Blocked = true
				analyzed.Reason = "File does not exist."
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
				analyzed.Reason = fmt.Sprintf("File '%s' not found.", relPath)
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
				if bestScore >= exactMatchScore {
					analyzed.Tier = TierGreen
				} else if bestScore >= minYellowScore {
					analyzed.Tier = TierYellow
				} else {
					analyzed.Tier = TierRed
				}
				analyzed.CanApply = true
			default:
				analyzed.Tier = TierYellow
				analyzed.CanApply = true
				if op.Kind == OpReplaceAll {
					analyzed.Reason = fmt.Sprintf("%d occurrences will be replaced.", len(cands))
				} else {
					analyzed.Reason = fmt.Sprintf("%d occurrences found — pick target line.", len(cands))
				}
			}
		}

		res.Operations = append(res.Operations, analyzed)
	}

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

// ApplySelected applies confirmed edits.
func ApplySelected(root string, rawOps []ParsedOp, selectedIDs map[string]int) (appliedIDs []string, err error) {
	analysis, err := AnalyzeWorkspace(root, rawOps)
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

	if err := createUndoSnapshot(root, affectedPaths); err != nil {
		return nil, fmt.Errorf("saving undo backup: %w", err)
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
	return appliedIDs, nil
}

func applyFileOps(absPath string, ops []AnalyzedOp) error {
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
			return os.WriteFile(absPath, []byte(op.Replace), 0o644)
		}
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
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

	return os.WriteFile(absPath, []byte(content), 0o644)
}

func createUndoSnapshot(root string, affected map[string]bool) error {
	cacheDir, err := paths.CacheDir()
	if err != nil {
		return err
	}
	undoDir := filepath.Join(cacheDir, undoSubDir, latestUndoDir)
	_ = os.RemoveAll(undoDir)
	if err := os.MkdirAll(undoDir, 0o755); err != nil {
		return err
	}

	var manifest strings.Builder
	for abs := range affected {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			continue
		}
		relPosix := filepath.ToSlash(rel)
		data, err := os.ReadFile(abs)
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Fprintf(&manifest, "NEW\t%s\n", relPosix)
			}
			continue
		}
		bakPath := filepath.Join(undoDir, rel)
		if err := os.MkdirAll(filepath.Dir(bakPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(bakPath, data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "MOD\t%s\n", relPosix)
	}
	return os.WriteFile(filepath.Join(undoDir, undoManifestFile), []byte(manifest.String()), 0o644)
}

// UndoLatest reverts latest apply.
func UndoLatest(root string) (restoredCount int, err error) {
	cacheDir, err := paths.CacheDir()
	if err != nil {
		return 0, err
	}
	undoDir := filepath.Join(cacheDir, undoSubDir, latestUndoDir)
	manifestData, err := os.ReadFile(filepath.Join(undoDir, undoManifestFile))
	if err != nil {
		if os.IsNotExist(err) {
			return 0, fmt.Errorf("no undo history found")
		}
		return 0, err
	}

	var errs []error
	lines := strings.Split(strings.TrimSpace(string(manifestData)), "\n")
	for _, ln := range lines {
		fields := strings.SplitN(ln, "\t", 2)
		if len(fields) != 2 {
			continue
		}
		status, relPosix := fields[0], fields[1]
		targetAbs, _, pathErr := resolveSafeProjectPath(root, relPosix)
		if pathErr != nil {
			errs = append(errs, pathErr)
			continue
		}
		if status == "NEW" {
			if rmErr := os.Remove(targetAbs); rmErr != nil && !os.IsNotExist(rmErr) {
				errs = append(errs, fmt.Errorf("removing %s: %w", relPosix, rmErr))
				continue
			}
			restoredCount++
			continue
		}
		bakPath := filepath.Join(undoDir, filepath.FromSlash(relPosix))
		data, readErr := os.ReadFile(bakPath)
		if readErr != nil {
			errs = append(errs, fmt.Errorf("reading backup %s: %w", relPosix, readErr))
			continue
		}
		if mkErr := os.MkdirAll(filepath.Dir(targetAbs), 0o755); mkErr != nil {
			errs = append(errs, fmt.Errorf("creating dir for %s: %w", relPosix, mkErr))
			continue
		}
		if wErr := os.WriteFile(targetAbs, data, 0o644); wErr != nil {
			errs = append(errs, fmt.Errorf("restoring %s: %w", relPosix, wErr))
			continue
		}
		restoredCount++
	}
	if len(errs) > 0 {
		return restoredCount, errors.Join(errs...)
	}
	if rmErr := os.RemoveAll(undoDir); rmErr != nil {
		return restoredCount, fmt.Errorf("clearing undo cache: %w", rmErr)
	}
	return restoredCount, nil
}
