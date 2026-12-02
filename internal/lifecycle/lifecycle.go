package lifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/doctor"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	latestReleaseAPI   = "https://api.github.com/repos/eraygdev/reta-toolkit/releases/latest"
	releaseHTTPTimeout = 20 * time.Second
	maxBinarySizeBytes = 100 * 1024 * 1024
	maxChecksumBytes   = 1024 * 1024
)

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func expectedAssetName() string {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	return fmt.Sprintf("reta-%s-%s%s", runtime.GOOS, runtime.GOARCH, ext)
}

func targetInstallBinary() (string, error) {
	if runtime.GOOS == "windows" {
		return filepath.Join(paths.WindowsBinDir(), "reta.exe"), nil
	}
	return paths.LocalBinFile()
}

func installBuiltBinary(tmpPath, exePath string) error {
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(exePath); err == nil {
			oldPath := exePath + ".old"
			_ = os.Remove(oldPath)
			if err := os.Rename(exePath, oldPath); err != nil {
				_ = os.Remove(tmpPath)
				return err
			}
			if err := os.Rename(tmpPath, exePath); err != nil {
				_ = os.Rename(oldPath, exePath)
				return err
			}
			_ = os.Remove(oldPath)
			return nil
		}
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func replaceBinary(exePath string, newBytes []byte) error {
	newPath := exePath + ".new"
	if err := os.WriteFile(newPath, newBytes, 0o755); err != nil {
		return err
	}
	return installBuiltBinary(newPath, exePath)
}

func localReinstallAction() int {
	retaRoot, err := paths.RetaRoot()
	if err != nil {
		ui.StatusErr(os.Stderr, err.Error())
		return 1
	}
	targetBin, err := targetInstallBinary()
	if err != nil {
		ui.StatusErr(os.Stderr, err.Error())
		return 1
	}
	if runtime.GOOS != "windows" {
		installSh := filepath.Join(retaRoot, "install.sh")
		if _, statErr := os.Stat(installSh); statErr != nil {
			installSh = "install.sh"
		}
		if _, statErr := os.Stat(installSh); statErr == nil {
			fmt.Println("Running installation script...")
			cmd := exec.Command(installSh)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if runErr := cmd.Run(); runErr == nil {
				ui.StatusOK(os.Stdout, "Installation script completed successfully.")
				return 0
			} else {
				ui.StatusWarn(os.Stdout, fmt.Sprintf("install.sh failed (%v); falling back to go build.", runErr))
			}
		}
	}

	fmt.Println("Rebuilding binary locally...")
	buildDir := retaRoot
	if _, statErr := os.Stat(filepath.Join(".", "cmd", "reta")); statErr == nil {
		if cwd, wdErr := os.Getwd(); wdErr == nil {
			buildDir = cwd
		}
	}
	if err := os.MkdirAll(filepath.Dir(targetBin), 0o755); err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Creating binary directory failed: %v", err))
		return 1
	}
	tmpBin := targetBin + ".new"
	buildCmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", tmpBin, "./cmd/reta")
	buildCmd.Dir = buildDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		_ = os.Remove(tmpBin)
		ui.StatusErr(os.Stderr, fmt.Sprintf("Build failed: %v", err))
		return 1
	}
	if err := installBuiltBinary(tmpBin, targetBin); err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Installing binary failed: %v", err))
		return 1
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("Rebuilt binary at %s", targetBin))
	return 0
}

func updateFromGitRepo(retaRoot string, isPullOnly bool) int {
	oldVer := strings.TrimSpace(reta.VersionRaw)
	oldHeadBytes, headErr := exec.Command("git", "-C", retaRoot, "rev-parse", "HEAD").Output()
	oldHead := ""
	if headErr == nil {
		oldHead = strings.TrimSpace(string(oldHeadBytes))
	}

	fmt.Println("Pulling from origin...")
	pullCmd := exec.Command("git", "-C", retaRoot, "pull", "--rebase")
	pullCmd.Stdout = os.Stdout
	pullCmd.Stderr = os.Stderr
	if err := pullCmd.Run(); err != nil {
		fmt.Println("")
		stOut, _ := exec.Command("git", "-C", retaRoot, "status", "--porcelain").Output()
		if strings.TrimSpace(string(stOut)) != "" {
			ui.StatusErr(os.Stderr, "You have uncommitted changes in ~/.reta.")
			fmt.Fprintln(os.Stderr, "         git pull --rebase needs a clean working tree.")
		} else {
			ui.StatusErr(os.Stderr, "git pull --rebase failed. Run manually: cd ~/.reta && git pull --rebase")
		}
		return 1
	}

	if isPullOnly {
		ui.StatusOK(os.Stdout, "Pull completed successfully.")
		return 0
	}

	newHeadBytes, newHeadErr := exec.Command("git", "-C", retaRoot, "rev-parse", "HEAD").Output()
	newHead := ""
	if newHeadErr == nil {
		newHead = strings.TrimSpace(string(newHeadBytes))
	}
	newVerBytes, err := os.ReadFile(filepath.Join(retaRoot, "VERSION"))
	newVer := oldVer
	if err == nil {
		newVer = strings.TrimSpace(string(newVerBytes))
	}

	fmt.Println("")
	if oldHead != "" && oldHead == newHead {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Already up to date (%s).", newVer))
	} else {
		fmt.Println("Changes:")
		diffCmd := exec.Command("git", "-C", retaRoot, "diff", "--stat", oldHead, newHead)
		if diffOut, err := diffCmd.Output(); err == nil {
			for _, ln := range strings.Split(strings.TrimSpace(string(diffOut)), "\n") {
				if ln != "" {
					fmt.Printf("  %s\n", ln)
				}
			}
		}
		fmt.Println("")
		if oldVer != newVer {
			ui.StatusOK(os.Stdout, fmt.Sprintf("Version: %s -> %s", oldVer, newVer))
		} else {
			ui.PrintDim(os.Stdout, fmt.Sprintf("Version: %s (unchanged)", newVer))
		}
	}

	return localReinstallAction()
}

func parseChecksums(raw string) map[string]string {
	sums := make(map[string]string)
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		sums[name] = strings.ToLower(fields[0])
	}
	return sums
}

func verifyAssetChecksum(data []byte, assetName, checksumBody string) error {
	sums := parseChecksums(checksumBody)
	expected, ok := sums[assetName]
	if !ok || expected == "" {
		return fmt.Errorf("checksum entry missing for %s", assetName)
	}
	actualBytes := sha256.Sum256(data)
	actual := hex.EncodeToString(actualBytes[:])
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", assetName, actual, expected)
	}
	return nil
}

func downloadBytes(client *http.Client, rawURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request for %s: %w", rawURL, err)
	}
	req.Header.Set("User-Agent", "reta-cli")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("download exceeds %d byte limit", maxBytes)
	}
	return data, nil
}

func updateFromRelease(retaRoot string) int {
	curVer := strings.TrimPrefix(strings.TrimSpace(reta.VersionRaw), "v")
	client := &http.Client{Timeout: releaseHTTPTimeout}

	req, err := http.NewRequest("GET", latestReleaseAPI, nil)
	if err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Failed to create release request: %v", err))
		return 1
	}
	req.Header.Set("User-Agent", "reta-cli")
	resp, err := client.Do(req)
	if err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Failed to check latest release: %v", err))
		return 1
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		ui.StatusWarn(os.Stderr, "No published GitHub Releases found yet.")
		return 1
	}
	if resp.StatusCode != http.StatusOK {
		ui.StatusErr(os.Stderr, fmt.Sprintf("GitHub API returned status %d", resp.StatusCode))
		return 1
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Invalid release metadata: %v", err))
		return 1
	}

	latestVer := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if latestVer == "" || latestVer == curVer {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Already up to date (%s).", curVer))
		if err := doctor.EnsureBaseMK(retaRoot); err != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("failed to refresh base.mk: %v", err))
		}
		return 0
	}

	wantAsset := expectedAssetName()
	downloadURL := ""
	checksumURL := ""
	for _, a := range rel.Assets {
		if a.Name == wantAsset {
			downloadURL = a.BrowserDownloadURL
		} else if a.Name == "checksums.txt" {
			checksumURL = a.BrowserDownloadURL
		}
	}
	if downloadURL == "" {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Release %s has no binary for %s.", rel.TagName, wantAsset))
		return 1
	}
	if checksumURL == "" {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Release %s is missing checksums.txt.", rel.TagName))
		return 1
	}

	fmt.Printf("Downloading %s (%s)...\n", rel.TagName, wantAsset)
	checksumBytes, err := downloadBytes(client, checksumURL, maxChecksumBytes)
	if err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Failed to download checksums: %v", err))
		return 1
	}
	binBytes, err := downloadBytes(client, downloadURL, maxBinarySizeBytes)
	if err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Failed to download binary: %v", err))
		return 1
	}
	if err := verifyAssetChecksum(binBytes, wantAsset, string(checksumBytes)); err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Checksum verification failed: %v", err))
		return 1
	}

	exePath, err := os.Executable()
	if err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Cannot determine executable path: %v", err))
		return 1
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	if err := replaceBinary(exePath, binBytes); err != nil {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Failed to replace %s: %v", exePath, err))
		return 1
	}

	if err := doctor.EnsureBaseMK(retaRoot); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("updated binary, but failed to refresh base.mk: %v", err))
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("Updated reta: %s -> %s", curVer, latestVer))
	return 0
}

// RunUpdate updates reta.
func RunUpdate(args []string) error {
	parser := cli.NewParser()
	var shouldForceBinary bool
	var isPullOnly bool
	var isLocalReinstall bool
	var showHelp bool
	parser.Bool(&shouldForceBinary, "binary", "")
	parser.Bool(&isPullOnly, "pull", "")
	parser.Bool(&isLocalReinstall, "local", "")
	parser.Bool(&isLocalReinstall, "install", "")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		fmt.Println("Usage: reta update [--binary] [--pull] [--local|--install]")
		fmt.Println("")
		fmt.Println("Pull latest changes in ~/.reta (git install) and run installer, or update from releases.")
		fmt.Println("  --binary    Force update from prebuilt GitHub release binary")
		fmt.Println("  --pull      Only pull git changes without running installer")
		fmt.Println("  --local     Run local installer/rebuild without git pull")
		return nil
	}

	if isLocalReinstall || (len(pos) > 0 && pos[0] == "install") {
		if code := localReinstallAction(); code != 0 {
			return cli.Exit(code, "")
		}
		return nil
	}

	retaRoot, err := paths.RetaRoot()
	if err != nil {
		return cli.Wrap(1, err, "")
	}
	if !shouldForceBinary {
		if info, statErr := os.Stat(filepath.Join(retaRoot, ".git")); statErr == nil && info.IsDir() {
			if code := updateFromGitRepo(retaRoot, isPullOnly); code != 0 {
				return cli.Exit(code, "")
			}
			return nil
		}
	}
	if code := updateFromRelease(retaRoot); code != 0 {
		return cli.Exit(code, "")
	}
	return nil
}

func isWithinRoot(candidate, root string) bool {
	if candidate == "" || root == "" {
		return false
	}
	cleanCand := filepath.Clean(candidate)
	cleanRoot := filepath.Clean(root)
	return cleanCand == cleanRoot || strings.HasPrefix(cleanCand, cleanRoot+string(filepath.Separator))
}

func isRetaManagedSymlink(targetBin, retaRoot string) (bool, string) {
	rawLink, err := os.Readlink(targetBin)
	if err != nil {
		return false, ""
	}
	if !filepath.IsAbs(rawLink) {
		rawLink = filepath.Join(filepath.Dir(targetBin), rawLink)
	}
	if isWithinRoot(rawLink, retaRoot) {
		return true, rawLink
	}
	resolvedLink, linkErr := filepath.EvalSymlinks(targetBin)
	if linkErr != nil || resolvedLink == "" {
		return false, rawLink
	}
	resolvedRoot, rootErr := filepath.EvalSymlinks(retaRoot)
	if rootErr == nil && isWithinRoot(resolvedLink, resolvedRoot) {
		return true, resolvedLink
	}
	return isWithinRoot(resolvedLink, retaRoot), resolvedLink
}

// RunUninstall removes reta.
func RunUninstall(args []string) error {
	parser := cli.NewParser()
	var shouldKeepSource bool
	var shouldAssumeYes bool
	var showHelp bool

	parser.Bool(&shouldKeepSource, "keep", "")
	parser.Bool(&shouldKeepSource, "keep-source", "")
	parser.Bool(&shouldAssumeYes, "yes", "y")
	parser.Bool(&showHelp, "help", "h")

	_, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		fmt.Println("Usage: reta uninstall [--keep] [-y]")
		fmt.Println("")
		fmt.Println("  --keep       Remove only the PATH binary/symlink; keep ~/.reta")
		fmt.Println("  -y, --yes    Skip confirmation prompts")
		return nil
	}

	retaRoot, err := paths.RetaRoot()
	if err != nil {
		return cli.Wrap(1, err, "")
	}

	fmt.Println("reta uninstall")
	fmt.Println("")

	if runtime.GOOS == "windows" {
		binPath := filepath.Join(paths.WindowsBinDir(), "reta.exe")
		if _, err := os.Stat(binPath); err == nil {
			if err := os.Remove(binPath); err != nil {
				oldPath := binPath + ".old"
				_ = os.Remove(oldPath)
				if rErr := os.Rename(binPath, oldPath); rErr == nil {
					ui.StatusWarn(os.Stdout, fmt.Sprintf("%s is in use; renamed to %s (delete after closing terminal)", binPath, oldPath))
				} else {
					ui.StatusWarn(os.Stdout, fmt.Sprintf("Could not remove %s (%v); delete it manually", binPath, err))
				}
			} else {
				ui.StatusOK(os.Stdout, fmt.Sprintf("removed %s", binPath))
			}
		}
	} else {
		targetBin, binErr := paths.LocalBinFile()
		if binErr == nil {
			if fi, err := os.Lstat(targetBin); err == nil {
				if fi.Mode()&os.ModeSymlink != 0 {
					isManaged, targetDesc := isRetaManagedSymlink(targetBin, retaRoot)
					if isManaged {
						if rmErr := os.Remove(targetBin); rmErr != nil {
							ui.StatusWarn(os.Stdout, fmt.Sprintf("could not remove %s: %v", targetBin, rmErr))
						} else {
							ui.StatusOK(os.Stdout, fmt.Sprintf("removed %s", targetBin))
						}
					} else {
						ui.StatusWarn(os.Stdout, fmt.Sprintf("%s points to %s, leaving it alone", targetBin, targetDesc))
					}
				} else if fi.Mode().IsRegular() {
					if rmErr := os.Remove(targetBin); rmErr != nil {
						ui.StatusWarn(os.Stdout, fmt.Sprintf("could not remove %s: %v", targetBin, rmErr))
					} else {
						ui.StatusOK(os.Stdout, fmt.Sprintf("removed %s", targetBin))
					}
				}
			} else {
				ui.PrintDim(os.Stdout, fmt.Sprintf("%s not found (nothing to remove)", targetBin))
			}
		}

		var completions []string
		if bashComp, err := paths.BashCompletionFile(); err == nil {
			completions = append(completions, bashComp)
		}
		if zshComp, err := paths.ZshCompletionFile(); err == nil {
			completions = append(completions, zshComp)
		}
		for _, comp := range completions {
			if _, err := os.Lstat(comp); err == nil {
				_ = os.Remove(comp)
				ui.StatusOK(os.Stdout, fmt.Sprintf("removed %s", comp))
			}
		}
	}

	if shouldKeepSource {
		ui.StatusOK(os.Stdout, fmt.Sprintf("kept %s (--keep)", retaRoot))
		return nil
	}

	if cacheDir, err := paths.CacheDir(); err == nil {
		_ = os.RemoveAll(cacheDir)
	}

	fi, err := os.Lstat(retaRoot)
	if err != nil {
		ui.PrintDim(os.Stdout, fmt.Sprintf("%s not found", retaRoot))
		return nil
	}

	if fi.Mode()&os.ModeSymlink != 0 {
		target, _ := os.Readlink(retaRoot)
		ui.StatusOK(os.Stdout, fmt.Sprintf("%s is a symlink -> %s", retaRoot, target))
		_ = os.Remove(retaRoot)
		ui.StatusOK(os.Stdout, "removed symlink (source directory kept intact)")
		return nil
	}

	_, hasBin := os.Stat(filepath.Join(retaRoot, "bin", "reta"))
	_, hasBaseMK := os.Stat(filepath.Join(retaRoot, "lib", "base.mk"))
	if hasBin != nil && hasBaseMK != nil {
		return cli.Exit(1, "%s does not look like a reta installation.", retaRoot)
	}

	if !shouldAssumeYes {
		fmt.Printf("\nAbout to delete: %s\n", retaRoot)
		if !ui.ConfirmYes(os.Stdout, "Continue? [y/N] ") {
			ui.PrintDim(os.Stdout, "Cancelled.")
			return nil
		}
	}

	if err := os.RemoveAll(retaRoot); err != nil {
		return cli.Wrap(1, err, "")
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("removed %s", retaRoot))
	return nil
}
