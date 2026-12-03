package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// RetaDirName names root reta directory.
	RetaDirName = ".reta"
	// ConfigRootName names user config directory.
	ConfigRootName = ".config"
	// CacheRootName names user cache directory.
	CacheRootName = ".cache"
	// AppDirName names app subdirectory.
	AppDirName = "reta"
	// ConfigFilename names config file.
	ConfigFilename = "config"
	// PromptsFilename names saved prompts file.
	PromptsFilename = "prompts.json"
	// ProjectsFilename names tracked projects file.
	ProjectsFilename = "projects.txt"
	// JumpFilename names jump target file.
	JumpFilename = "last_path"
	// WatchStateFilename names active watcher state file.
	WatchStateFilename = "watch.json"
	// WatchLogFilename names background watcher log file.
	WatchLogFilename = "watch.log"
	// TerminalsDirName names active terminal CWD cache dir.
	TerminalsDirName = "terminals"
)

// HomeDir returns user home directory.
func HomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	return home, nil
}

// RetaRoot returns ~/.reta.
func RetaRoot() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, RetaDirName), nil
}

// ConfigDir returns ~/.config/reta.
func ConfigDir() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ConfigRootName, AppDirName), nil
}

// ConfigFile returns ~/.config/reta/config.
func ConfigFile() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ConfigFilename), nil
}

// PromptsFile returns ~/.config/reta/prompts.json.
func PromptsFile() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, PromptsFilename), nil
}

// ProjectsFile returns ~/.config/reta/projects.txt.
func ProjectsFile() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ProjectsFilename), nil
}

// CacheDir returns ~/.cache/reta.
func CacheDir() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, CacheRootName, AppDirName), nil
}

// JumpFile returns ~/.cache/reta/last_path.
func JumpFile() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, JumpFilename), nil
}

// WatchStateFile returns ~/.cache/reta/watch.json.
func WatchStateFile() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, WatchStateFilename), nil
}

// WatchLogFile returns ~/.cache/reta/watch.log.
func WatchLogFile() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, WatchLogFilename), nil
}

// TerminalsDir returns ~/.cache/reta/terminals.
func TerminalsDir() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, TerminalsDirName), nil
}

// LocalBinFile returns ~/.local/bin/reta.
func LocalBinFile() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin", AppDirName), nil
}

// BashCompletionFile returns bash completion path.
func BashCompletionFile() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "bash-completion", "completions", AppDirName), nil
}

// ZshCompletionFile returns zsh completion path.
func ZshCompletionFile() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".zfunc", "_"+AppDirName), nil
}

// WindowsBinDir returns Windows binary directory.
func WindowsBinDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), AppDirName, "bin")
}

// ExpandTilde expands leading home tilde.
func ExpandTilde(rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := HomeDir(); err == nil {
			if trimmed == "~" {
				return home
			}
			rel := filepath.FromSlash(strings.ReplaceAll(trimmed[2:], `\`, "/"))
			return filepath.Clean(filepath.Join(home, rel))
		}
	}
	return filepath.Clean(trimmed)
}

// ResolveAbs resolves clean absolute path.
func ResolveAbs(rawPath string) string {
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		abs = filepath.Clean(rawPath)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

// IsWithinDir checks child containment.
func IsWithinDir(parent, child string, shouldAllowEqual bool) bool {
	if parent == "" || child == "" {
		return false
	}
	cleanParent := filepath.Clean(parent)
	cleanChild := filepath.Clean(child)
	rel, err := filepath.Rel(cleanParent, cleanChild)
	if err != nil {
		return false
	}
	if rel == "." {
		return shouldAllowEqual
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ResolveExistingAncestor resolves nearest existing ancestor.
func ResolveExistingAncestor(absPath string) (string, error) {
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

// DisplayPath shortens home paths.
func DisplayPath(rawPath string) string {
	home, err := HomeDir()
	if err != nil {
		return rawPath
	}
	cleanPath := filepath.Clean(rawPath)
	candidates := []string{filepath.Clean(home)}
	if resolvedHome := ResolveAbs(home); resolvedHome != candidates[0] {
		candidates = append(candidates, resolvedHome)
	}
	for _, candidate := range candidates {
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
