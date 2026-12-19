package fsutil

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// UTF8BOM marks UTF-8 byte order.
	UTF8BOM = "\xef\xbb\xbf"
	// DefaultDirPerm sets standard directory permissions.
	DefaultDirPerm os.FileMode = 0o755
	// DefaultFilePerm sets standard file permissions.
	DefaultFilePerm os.FileMode = 0o644
	// DefaultExecPerm sets executable file permissions.
	DefaultExecPerm os.FileMode = 0o755
	// PrivateFilePerm restricts file to owner.
	PrivateFilePerm os.FileMode = 0o600
	// BytesPerKB represents one kilobyte.
	BytesPerKB = 1024
	// BytesPerMB represents one megabyte.
	BytesPerMB = 1024 * 1024
	// BytesPerGB represents one gigabyte.
	BytesPerGB       = 1024 * 1024 * 1024
	binaryProbeLimit = 4096
)

var gitignoreEnvRules = map[string]bool{
	".env":     true,
	"/.env":    true,
	".env*":    true,
	"/.env*":   true,
	"*.env":    true,
	"**/.env":  true,
	"**/.env*": true,
}

var osJunkFiles = map[string]bool{
	".DS_Store":   true,
	"Thumbs.db":   true,
	"desktop.ini": true,
}

var envTemplateFiles = map[string]bool{
	".env.example":  true,
	".env.sample":   true,
	".env.template": true,
}

var exportArtifactFiles = map[string]bool{
	"project_export.md":  true,
	"project_export.txt": true,
}

var ignoredVCSAndBuildDirs = map[string]bool{
	".git":          true,
	".hg":           true,
	".svn":          true,
	"__pycache__":   true,
	"venv":          true,
	".venv":         true,
	"env":           true,
	"node_modules":  true,
	"dist":          true,
	"build":         true,
	"target":        true,
	".next":         true,
	".nuxt":         true,
	".pytest_cache": true,
	".mypy_cache":   true,
	".ruff_cache":   true,
}

// IsEnvTemplateFile detects .env template files.
func IsEnvTemplateFile(name string) bool {
	return envTemplateFiles[name]
}

// IsExportArtifactFile detects generated export files.
func IsExportArtifactFile(name string) bool {
	return exportArtifactFiles[name]
}

// IsIgnoredVCSOrBuildDir detects VCS and build dirs.
func IsIgnoredVCSOrBuildDir(name string) bool {
	return ignoredVCSAndBuildDirs[name]
}

// FileExists reports path existence.
func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// IsRegularFile reports regular file status.
func IsRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// IsDir reports directory status.
func IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// IsEnvSecretFile detects secret .env files.
func IsEnvSecretFile(name string) bool {
	if name == ".env" {
		return true
	}
	return strings.HasPrefix(name, ".env.") && !IsEnvTemplateFile(name)
}

// IsOSJunkFile detects OS junk filenames.
func IsOSJunkFile(name string) bool {
	return osJunkFiles[name]
}

// IsBinaryBytes detects NUL bytes.
func IsBinaryBytes(rawBytes []byte) bool {
	limit := len(rawBytes)
	if limit > binaryProbeLimit {
		limit = binaryProbeLimit
	}
	return bytes.IndexByte(rawBytes[:limit], 0) >= 0
}

// NormalizeText strips BOM and CRLF.
func NormalizeText(raw string) string {
	cleaned := strings.TrimPrefix(raw, UTF8BOM)
	return strings.ReplaceAll(cleaned, "\r\n", "\n")
}

var testDirs = map[string]bool{
	"tests": true, "test": true, "__tests__": true,
	"testdata": true, "testutil": true, "testutils": true,
}

// IsTestDir checks test directory name.
func IsTestDir(name string) bool {
	return testDirs[strings.ToLower(name)]
}

// IsTestFilename checks test filename pattern.
func IsTestFilename(name string) bool {
	low := strings.ToLower(name)
	return strings.HasPrefix(low, "test_") ||
		strings.Contains(low, "_test.") ||
		strings.Contains(low, ".test.") ||
		strings.Contains(low, ".spec.") ||
		strings.HasSuffix(low, "_spec.rb") ||
		strings.HasSuffix(low, "test.java") ||
		strings.HasSuffix(low, "tests.java") ||
		strings.HasSuffix(low, "test.kt") ||
		low == "conftest.py"
}

// IsTestPath checks test file path.
func IsTestPath(relPosix string) bool {
	clean := strings.Trim(filepath.ToSlash(relPosix), "/")
	parts := strings.Split(clean, "/")
	for _, part := range parts[:len(parts)-1] {
		if IsTestDir(part) {
			return true
		}
	}
	return IsTestFilename(parts[len(parts)-1])
}

// IsEnvGitignored checks .env ignore rule.
func IsEnvGitignored(root string) bool {
	gitignoreBytes, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return false
	}
	for _, raw := range strings.Split(NormalizeText(string(gitignoreBytes)), "\n") {
		pat := strings.TrimSpace(raw)
		if pat == "" || strings.HasPrefix(pat, "#") {
			continue
		}
		if gitignoreEnvRules[pat] {
			return true
		}
	}
	return false
}

// ParseKeyValueFile parses key=value lines.
func ParseKeyValueFile(path string) (map[string]string, error) {
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	content := strings.TrimPrefix(string(rawBytes), UTF8BOM)
	values := make(map[string]string)
	for len(content) > 0 {
		nl := strings.IndexByte(content, '\n')
		var rawLine string
		if nl < 0 {
			rawLine = content
			content = ""
		} else {
			rawLine = content[:nl]
			content = content[nl+1:]
		}
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(val)
	}
	return values, nil
}

// WriteFileWithDir creates parent and writes.
func WriteFileWithDir(path string, content []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, DefaultDirPerm); err != nil {
			return fmt.Errorf("creating directory for %s: %w", path, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".reta-tmp-*")
	if err != nil {
		return fmt.Errorf("creating temp file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(content); err != nil {
		cleanup()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return fmt.Errorf("setting permissions on %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("closing %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

// WritePrivateFile writes owner-only file.
func WritePrivateFile(path string, content []byte) error {
	if err := WriteFileWithDir(path, content, PrivateFilePerm); err != nil {
		return err
	}
	if err := os.Chmod(path, PrivateFilePerm); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", path, err)
	}
	return nil
}

// LocalModuleReplace describes a local go.mod replace entry.
type LocalModuleReplace struct {
	ModulePath string
	TargetPath string
}

func stripGoModComment(line string) string {
	inDouble := false
	inBacktick := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\\' && inDouble && i+1 < len(line) {
			i++
			continue
		}
		if ch == '"' && !inBacktick {
			inDouble = !inDouble
			continue
		}
		if ch == '`' && !inDouble {
			inBacktick = !inBacktick
			continue
		}
		if !inDouble && !inBacktick && ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			return line[:i]
		}
	}
	return line
}

func isLocalGoModPath(target string) bool {
	if target == "" {
		return false
	}
	if target == "." || target == ".." || strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../") ||
		strings.HasPrefix(target, `.\`) || strings.HasPrefix(target, `..\`) ||
		strings.HasPrefix(target, "/") || strings.HasPrefix(target, `\`) {
		return true
	}
	if len(target) >= 2 && target[1] == ':' {
		return true
	}
	return filepath.IsAbs(target)
}

func parseGoModReplaceEntry(entry string) (LocalModuleReplace, bool) {
	left, right, ok := strings.Cut(entry, "=>")
	if !ok {
		return LocalModuleReplace{}, false
	}
	leftFields := strings.Fields(left)
	if len(leftFields) == 0 {
		return LocalModuleReplace{}, false
	}
	modPath := strings.Trim(leftFields[0], "\"`")

	target := strings.TrimSpace(right)
	if strings.HasPrefix(target, `"`) || strings.HasPrefix(target, "`") {
		unquoted, err := strconv.Unquote(target)
		if err != nil {
			return LocalModuleReplace{}, false
		}
		target = unquoted
	} else {
		rightFields := strings.Fields(target)
		if len(rightFields) != 1 {
			return LocalModuleReplace{}, false
		}
		target = rightFields[0]
	}

	if !isLocalGoModPath(target) {
		return LocalModuleReplace{}, false
	}
	return LocalModuleReplace{
		ModulePath: modPath,
		TargetPath: target,
	}, true
}

// ParseLocalGoModReplaces extracts local path replace directives.
func ParseLocalGoModReplaces(goModPath string) ([]LocalModuleReplace, error) {
	rawBytes, err := os.ReadFile(goModPath)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", goModPath, err)
	}
	content := NormalizeText(string(rawBytes))
	var replaces []LocalModuleReplace
	inReplaceBlock := false

	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(stripGoModComment(rawLine))
		if line == "" {
			continue
		}
		if inReplaceBlock {
			if line == ")" {
				inReplaceBlock = false
				continue
			}
			if rep, ok := parseGoModReplaceEntry(line); ok {
				replaces = append(replaces, rep)
			}
			continue
		}
		if line == "replace (" || strings.HasPrefix(line, "replace(") {
			inReplaceBlock = true
			continue
		}
		if strings.HasPrefix(line, "replace ") || strings.HasPrefix(line, "replace\t") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "replace"))
			if rep, ok := parseGoModReplaceEntry(rest); ok {
				replaces = append(replaces, rep)
			}
		}
	}
	return replaces, nil
}
