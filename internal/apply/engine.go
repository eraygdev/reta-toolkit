package apply

import (
	"crypto/rand"
	"encoding/hex"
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

// GenerateSessionToken creates a random hex token.
func GenerateSessionToken() (string, error) {
	b := make([]byte, tokenByteLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating session token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func resolveSafeProjectPath(root, rawPath string) (abs string, rel string, err error) {
	clean := strings.TrimSpace(rawPath)
	clean = strings.Trim(clean, "`\"'")
	clean = filepath.FromSlash(clean)
	if clean == "" {
		return "", "", fmt.Errorf("target file path is empty")
	}

	absPath := filepath.Clean(filepath.Join(root, clean))
	relPath, err := filepath.Rel(root, absPath)
	if err != nil || strings.HasPrefix(relPath, "..") || relPath == "." {
		return "", "", fmt.Errorf("path '%s' escapes project root", rawPath)
	}

	base := filepath.Base(absPath)
	if protectedPaths[base] || strings.HasPrefix(relPath, ".git"+string(filepath.Separator)) {
		return "", "", fmt.Errorf("modifying protected file '%s' is disallowed", relPath)
	}
	return absPath, filepath.ToSlash(relPath), nil
}

// AnalyzeWorkspace resolves parsed operations against project root.
func AnalyzeWorkspace(root string, rawOps []ParsedOp) (AnalyzeResult, error) {
	res := AnalyzeResult{
		Root:   root,
		Editor: config.Editor(),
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
				analyzed.Reason = "File does not exist."
			} else {
				analyzed.Tier = TierYellow
				analyzed.Score = 100
				analyzed.CanApply = true
				analyzed.Reason = "File will be deleted."
			}

		case OpWriteFile:
			if !exists {
				analyzed.Method = MethodNewFile
				analyzed.Tier = TierGreen
				analyzed.Score = 100
				analyzed.CanApply = true
				analyzed.Reason = "Create new file."
			} else {
				analyzed.Method = MethodFullFile
				analyzed.Tier = TierYellow
				analyzed.Score = 100
				analyzed.CanApply = true
				analyzed.Reason = "Overwrite entire existing file."
			}
			analyzed.Candidates = []MatchCandidate{{
				StartByte:   0,
				EndByte:     len(fileText),
				StartLine:   1,
				EndLine:     maxInt(1, strings.Count(fileText, "\n")+1),
				Score:       100,
				Method:      analyzed.Method,
				MatchedText: fileText,
				ReplaceText: op.Replace,
				Diff:        BuildUnifiedDiff(fileText, op.Replace, 1),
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
			case len(cands) == 0:
				analyzed.Tier = TierRed
				analyzed.Blocked = true
			case len(cands) == 1:
				if bestScore >= 100 {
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
		case TierRed:
			res.Summary.Red++
		}
	}
	return res, nil
}

// ApplySelected applies confirmed operations with automatic undo snapshot.
func ApplySelected(root string, rawOps []ParsedOp, selectedIDs map[string]int) (appliedCount int, err error) {
	analysis, err := AnalyzeWorkspace(root, rawOps)
	if err != nil {
		return 0, fmt.Errorf("analyzing workspace: %w", err)
	}

	var toApply []AnalyzedOp
	affectedPaths := make(map[string]bool)

	for _, op := range analysis.Operations {
		candIdx, isSelected := selectedIDs[op.ID]
		if !isSelected || op.Blocked {
			continue
		}
		if candIdx >= 0 && candIdx < len(op.Candidates) {
			op.SelectedIdx = candIdx
		}
		toApply = append(toApply, op)
		affectedPaths[op.AbsPath] = true
	}

	if len(toApply) == 0 {
		return 0, nil
	}

	if err := createUndoSnapshot(root, affectedPaths); err != nil {
		return 0, fmt.Errorf("saving undo backup: %w", err)
	}

	fileGroups := make(map[string][]AnalyzedOp)
	for _, op := range toApply {
		fileGroups[op.AbsPath] = append(fileGroups[op.AbsPath], op)
	}

	for absPath, ops := range fileGroups {
		if err := applyFileOps(absPath, ops); err != nil {
			return appliedCount, fmt.Errorf("patching %s: %w", absPath, err)
		}
		appliedCount += len(ops)
	}
	return appliedCount, nil
}

func applyFileOps(absPath string, ops []AnalyzedOp) error {
	for _, op := range ops {
		if op.Kind == OpDeleteFile {
			return os.Remove(absPath)
		}
		if op.Kind == OpWriteFile {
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
		return reps[i].start > reps[j].start
	})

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

// UndoLatest restores files modified by the most recent apply.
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

	lines := strings.Split(strings.TrimSpace(string(manifestData)), "\n")
	for _, ln := range lines {
		fields := strings.SplitN(ln, "\t", 2)
		if len(fields) != 2 {
			continue
		}
		status, relPosix := fields[0], fields[1]
		targetAbs := filepath.Join(root, filepath.FromSlash(relPosix))
		if status == "NEW" {
			_ = os.Remove(targetAbs)
			restoredCount++
			continue
		}
		bakPath := filepath.Join(undoDir, filepath.FromSlash(relPosix))
		data, err := os.ReadFile(bakPath)
		if err != nil {
			continue
		}
		if err := os.WriteFile(targetAbs, data, 0o644); err == nil {
			restoredCount++
		}
	}
	_ = os.RemoveAll(undoDir)
	return restoredCount, nil
}
