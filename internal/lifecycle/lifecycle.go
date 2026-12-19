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
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/doctor"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/modules"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	latestReleaseAPI   = "https://api.github.com/repos/eraygdev/reta-toolkit/releases/latest"
	releaseHTTPTimeout = 20 * time.Second
	maxBinarySizeBytes = 100 * fsutil.BytesPerMB
	maxChecksumBytes   = fsutil.BytesPerMB
	goModFilename      = "go.mod"
)

type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type lifecycleDeps struct {
	stdout              io.Writer
	stderr              io.Writer
	httpClient          httpDoer
	releaseAPI          string
	goos                string
	goarch              string
	currentVersion      string
	retaRoot            func() (string, error)
	localBinFile        func() (string, error)
	windowsBinDir       func() string
	cacheDir            func() (string, error)
	bashCompletionFile  func() (string, error)
	zshCompletionFile   func() (string, error)
	executablePath      func() (string, error)
	lookPath            func(file string) (string, error)
	runCmd              func(dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error
	outputCmd           func(dir, name string, args ...string) ([]byte, error)
	confirm             func(w io.Writer, prompt string) bool
	hudEnabled          func() bool
	isWatcherRunning    func() bool
	stopBackgroundWatch func() (bool, int, error)
	watchRestartArgs    func() []string
	ensureBaseMK        func(retaRoot string) error
}

func defaultLifecycleDeps() lifecycleDeps {
	return lifecycleDeps{
		stdout:             os.Stdout,
		stderr:             os.Stderr,
		httpClient:         &http.Client{Timeout: releaseHTTPTimeout},
		releaseAPI:         latestReleaseAPI,
		goos:               runtime.GOOS,
		goarch:             runtime.GOARCH,
		currentVersion:     strings.TrimSpace(reta.VersionRaw),
		retaRoot:           paths.RetaRoot,
		localBinFile:       paths.LocalBinFile,
		windowsBinDir:      paths.WindowsBinDir,
		cacheDir:           paths.CacheDir,
		bashCompletionFile: paths.BashCompletionFile,
		zshCompletionFile:  paths.ZshCompletionFile,
		executablePath:     os.Executable,
		lookPath:           exec.LookPath,
		runCmd: func(dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error {
			cmd := exec.Command(name, args...)
			if dir != "" {
				cmd.Dir = dir
			}
			if len(env) > 0 {
				cmd.Env = env
			}
			cmd.Stdout = stdout
			cmd.Stderr = stderr
			return cmd.Run()
		},
		outputCmd: func(dir, name string, args ...string) ([]byte, error) {
			cmd := exec.Command(name, args...)
			if dir != "" {
				cmd.Dir = dir
			}
			return cmd.Output()
		},
		confirm:             ui.ConfirmYes,
		hudEnabled:          config.HUDEnabled,
		isWatcherRunning:    modules.IsWatcherRunning,
		stopBackgroundWatch: modules.StopWatcher,
		watchRestartArgs:    modules.WatchRestartArgs,
		ensureBaseMK:        doctor.EnsureBaseMK,
	}
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type updateOptions struct {
	shouldForceBinary bool
	isPullOnly        bool
	isLocalReinstall  bool
	shouldShowHelp    bool
	subTarget         string
}

type uninstallOptions struct {
	shouldKeepSource bool
	shouldAssumeYes  bool
	showHelp         bool
}

func assetNameFor(goos, goarch string) string {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	return fmt.Sprintf("reta-%s-%s%s", goos, goarch, ext)
}

func expectedAssetName() string {
	return assetNameFor(runtime.GOOS, runtime.GOARCH)
}

func targetInstallBinaryWith(deps lifecycleDeps) (string, error) {
	if deps.goos == "windows" {
		return filepath.Join(deps.windowsBinDir(), "reta.exe"), nil
	}
	return deps.localBinFile()
}

func targetInstallBinary() (string, error) {
	return targetInstallBinaryWith(defaultLifecycleDeps())
}

func installBuiltBinaryForOS(goos, tmpPath, exePath string) error {
	if goos == "windows" {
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

func installBuiltBinary(tmpPath, exePath string) error {
	return installBuiltBinaryForOS(runtime.GOOS, tmpPath, exePath)
}

func replaceBinary(exePath string, newBytes []byte) error {
	newPath := exePath + ".new"
	if err := os.WriteFile(newPath, newBytes, fsutil.DefaultExecPerm); err != nil {
		return err
	}
	return installBuiltBinary(newPath, exePath)
}

func restartHUDWithBinaryDeps(binPath string, deps lifecycleDeps) {
	if !deps.hudEnabled() {
		ui.PrintDim(deps.stdout, "Clipboard HUD watcher: disabled (config hud=off)")
		return
	}
	if !deps.isWatcherRunning() {
		ui.PrintDim(deps.stdout, "Clipboard HUD watcher: enabled (not running)")
		return
	}

	_, oldPID, stopErr := deps.stopBackgroundWatch()
	if stopErr != nil {
		ui.StatusWarn(deps.stderr, fmt.Sprintf("stopping old HUD watcher (PID %d): %v", oldPID, stopErr))
		return
	}

	var restartArgs []string
	if deps.watchRestartArgs != nil {
		restartArgs = deps.watchRestartArgs()
	}
	if len(restartArgs) == 0 {
		return
	}
	env := append(os.Environ(), "RETA_HINTS=off")
	if startErr := deps.runCmd("", env, deps.stdout, deps.stderr, binPath, restartArgs...); startErr != nil {
		ui.StatusWarn(deps.stderr, fmt.Sprintf("restarting HUD watcher with %s (old PID %d): %v", binPath, oldPID, startErr))
		return
	}
	ui.PrintDim(deps.stdout, fmt.Sprintf("Stopped previous HUD watcher (PID %d)", oldPID))
}

func refreshAssetsWithBinaryDeps(binPath, retaRoot string, deps lifecycleDeps) {
	if err := deps.runCmd("", nil, deps.stdout, deps.stderr, binPath, "doctor", "--fix"); err == nil {
		return
	}
	if fallbackErr := deps.ensureBaseMK(retaRoot); fallbackErr != nil {
		ui.StatusWarn(deps.stdout, fmt.Sprintf("failed to refresh base.mk: %v", fallbackErr))
	}
}

func resolveGoModTargetDir(baseDir, rawTarget string) string {
	if filepath.IsAbs(rawTarget) {
		return rawTarget
	}
	return filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(rawTarget)))
}

func validateLocalGoModReplaces(buildDir string) error {
	resolvedBuildDir := buildDir
	if evalDir, err := filepath.EvalSymlinks(buildDir); err == nil {
		resolvedBuildDir = evalDir
	}
	goModPath := filepath.Join(resolvedBuildDir, goModFilename)
	if !fsutil.FileExists(goModPath) {
		return nil
	}
	replaces, err := fsutil.ParseLocalGoModReplaces(goModPath)
	if err != nil {
		return cli.Wrap(1, err, "reading %s", goModPath)
	}
	for _, rep := range replaces {
		targetDir := resolveGoModTargetDir(resolvedBuildDir, rep.TargetPath)
		if !fsutil.FileExists(filepath.Join(targetDir, goModFilename)) {
			return cli.Exit(1, "local module replace for %s not found at %s (clone sibling repo or run 'reta update --binary')", rep.ModulePath, targetDir)
		}
	}
	return nil
}

func syncLocalModuleRepos(retaRoot string, deps lifecycleDeps) {
	resolvedRoot := retaRoot
	if evalRoot, err := filepath.EvalSymlinks(retaRoot); err == nil {
		resolvedRoot = evalRoot
	}
	goModPath := filepath.Join(resolvedRoot, goModFilename)
	if !fsutil.FileExists(goModPath) {
		return
	}
	replaces, err := fsutil.ParseLocalGoModReplaces(goModPath)
	if err != nil {
		return
	}
	for _, rep := range replaces {
		targetDir := resolveGoModTargetDir(resolvedRoot, rep.TargetPath)
		if !fsutil.FileExists(filepath.Join(targetDir, ".git")) {
			continue
		}
		name := filepath.Base(rep.ModulePath)
		if status := gitOutputTrimmed(deps, "-C", targetDir, "status", "--porcelain"); status != "" {
			ui.StatusWarn(deps.stdout, fmt.Sprintf("skipping pull for local module %s (uncommitted changes)", name))
			continue
		}
		if upstream := gitOutputTrimmed(deps, "-C", targetDir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); upstream == "" {
			continue
		}
		if pullErr := deps.runCmd("", nil, deps.stdout, deps.stderr, "git", "-C", targetDir, "pull", "--rebase"); pullErr != nil {
			ui.StatusWarn(deps.stdout, fmt.Sprintf("could not pull local module %s; using current checkout", name))
			continue
		}
		ui.StatusOK(deps.stdout, fmt.Sprintf("synced local module %s", name))
	}
}

func verifyIntegratedCommandsDeps(binPath string, deps lifecycleDeps) {
	checks := []struct {
		name string
		env  []string
		args []string
	}{
		{"port", nil, []string{"port", "--help"}},
		{"clean", nil, []string{"clean", "--help"}},
		{"export", []string{"RETA_INTERNAL=1"}, []string{"export", "--help"}},
	}
	baseEnv := append(os.Environ(), "NO_COLOR=1")
	for _, chk := range checks {
		env := append(append([]string{}, baseEnv...), chk.env...)
		if err := deps.runCmd("", env, io.Discard, io.Discard, binPath, chk.args...); err != nil {
			ui.StatusWarn(deps.stderr, fmt.Sprintf("integration check failed for 'reta %s': %v", chk.name, err))
			return
		}
	}
	ui.StatusOK(deps.stdout, "Verified integrations (port, clean, export)")
}

func tryInstallScript(retaRoot, targetBin string, deps lifecycleDeps) (string, bool) {
	if deps.goos == "windows" {
		return "", false
	}
	installSh := filepath.Join(retaRoot, "install.sh")
	if _, statErr := os.Stat(installSh); statErr != nil {
		return "", false
	}

	palette := ui.Colors()
	fmt.Fprintf(deps.stdout, "%sRunning installation script...%s\n", palette.Cyan, palette.Reset)
	if runErr := deps.runCmd("", nil, deps.stdout, deps.stderr, installSh); runErr != nil {
		ui.StatusWarn(deps.stdout, fmt.Sprintf("install.sh failed (%v); falling back to go build.", runErr))
		return "", false
	}
	ui.StatusOK(deps.stdout, "Installation script completed successfully.")
	return targetBin, true
}

func resolveLocalBuildDir(retaRoot string) (string, error) {
	buildDir := retaRoot
	if _, statErr := os.Stat(filepath.Join(".", "cmd", "reta")); statErr == nil {
		if cwd, wdErr := os.Getwd(); wdErr == nil {
			buildDir = cwd
		}
	}
	if resolved, err := filepath.EvalSymlinks(buildDir); err == nil {
		buildDir = resolved
	}
	if _, statErr := os.Stat(filepath.Join(buildDir, "cmd", "reta")); statErr != nil {
		return "", cli.Exit(1, "source files not found in %s (--local requires a git source checkout)", buildDir)
	}
	return buildDir, nil
}

func buildAndInstallBinary(buildDir, targetBin string, deps lifecycleDeps) error {
	if _, goErr := deps.lookPath("go"); goErr != nil {
		return cli.Exit(1, "'go' is required for --local rebuild")
	}
	if err := validateLocalGoModReplaces(buildDir); err != nil {
		return err
	}

	palette := ui.Colors()
	fmt.Fprintf(deps.stdout, "%sRebuilding binary locally...%s\n", palette.Cyan, palette.Reset)
	if err := os.MkdirAll(filepath.Dir(targetBin), fsutil.DefaultDirPerm); err != nil {
		return cli.Wrap(1, err, "creating binary directory")
	}
	tmpBin := targetBin + ".new"
	env := append(os.Environ(), "CGO_ENABLED=0")
	if err := deps.runCmd(buildDir, env, deps.stdout, deps.stderr, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", tmpBin, "./cmd/reta"); err != nil {
		_ = os.Remove(tmpBin)
		return cli.Wrap(1, err, "building binary")
	}
	if err := installBuiltBinaryForOS(deps.goos, tmpBin, targetBin); err != nil {
		return cli.Wrap(1, err, "installing binary %s", targetBin)
	}
	ui.StatusOK(deps.stdout, fmt.Sprintf("Rebuilt binary at %s", targetBin))
	return nil
}

func localReinstallActionWith(deps lifecycleDeps) (string, error) {
	retaRoot, err := deps.retaRoot()
	if err != nil {
		return "", cli.Wrap(1, err, "resolving reta root")
	}
	targetBin, err := targetInstallBinaryWith(deps)
	if err != nil {
		return "", cli.Wrap(1, err, "resolving install path")
	}
	buildDir, buildErr := resolveLocalBuildDir(retaRoot)
	scriptDir := retaRoot
	if buildErr == nil && buildDir != "" {
		scriptDir = buildDir
	}
	if binPath, ok := tryInstallScript(scriptDir, targetBin, deps); ok {
		return binPath, nil
	}
	if buildErr != nil {
		return "", buildErr
	}
	if err := buildAndInstallBinary(buildDir, targetBin, deps); err != nil {
		return "", err
	}
	refreshAssetsWithBinaryDeps(targetBin, retaRoot, deps)
	return targetBin, nil
}

func gitOutputTrimmed(deps lifecycleDeps, args ...string) string {
	out, err := deps.outputCmd("", "git", args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func pullGitRepo(retaRoot string, deps lifecycleDeps) error {
	palette := ui.Colors()
	fmt.Fprintf(deps.stdout, "%sPulling from origin...%s\n", palette.Cyan, palette.Reset)
	if err := deps.runCmd("", nil, deps.stdout, deps.stderr, "git", "-C", retaRoot, "pull", "--rebase"); err == nil {
		return nil
	}
	fmt.Fprintln(deps.stdout)
	if status := gitOutputTrimmed(deps, "-C", retaRoot, "status", "--porcelain"); status != "" {
		ui.StatusErr(deps.stderr, "You have uncommitted changes in ~/.reta.")
		fmt.Fprintln(deps.stderr, "         git pull --rebase needs a clean working tree.")
	} else {
		ui.StatusErr(deps.stderr, "git pull --rebase failed. Run manually: cd ~/.reta && git pull --rebase")
	}
	return cli.Exit(1, "")
}

func reportGitUpdateDiff(retaRoot, oldHead, oldVer string, deps lifecycleDeps) {
	palette := ui.Colors()
	newHead := gitOutputTrimmed(deps, "-C", retaRoot, "rev-parse", "HEAD")
	newVer := oldVer
	if verBytes, err := os.ReadFile(filepath.Join(retaRoot, "VERSION")); err == nil {
		newVer = strings.TrimSpace(string(verBytes))
	}

	fmt.Fprintln(deps.stdout)
	if oldHead != "" && oldHead == newHead {
		ui.StatusOK(deps.stdout, fmt.Sprintf("Already up to date (%s).", newVer))
		return
	}

	fmt.Fprintf(deps.stdout, "%sChanges:%s\n", palette.Yellow, palette.Reset)
	if diffOut, err := deps.outputCmd("", "git", "-C", retaRoot, "diff", "--stat", oldHead, newHead); err == nil {
		for _, ln := range strings.Split(strings.TrimSpace(string(diffOut)), "\n") {
			if ln != "" {
				fmt.Fprintf(deps.stdout, "  %s%s%s\n", palette.Dim, ln, palette.Reset)
			}
		}
	}
	fmt.Fprintln(deps.stdout)
	if oldVer != newVer {
		ui.StatusOK(deps.stdout, fmt.Sprintf("Version: %s -> %s", oldVer, newVer))
	} else {
		ui.PrintDim(deps.stdout, fmt.Sprintf("Version: %s (unchanged)", newVer))
	}
}

func updateFromGitRepoWith(retaRoot string, isPullOnly bool, deps lifecycleDeps) error {
	oldVer := deps.currentVersion
	oldHead := gitOutputTrimmed(deps, "-C", retaRoot, "rev-parse", "HEAD")

	if err := pullGitRepo(retaRoot, deps); err != nil {
		return err
	}
	syncLocalModuleRepos(retaRoot, deps)
	if isPullOnly {
		ui.StatusOK(deps.stdout, "Pull completed successfully.")
		return nil
	}

	reportGitUpdateDiff(retaRoot, oldHead, oldVer, deps)
	binPath, err := localReinstallActionWith(deps)
	if err != nil {
		return err
	}
	verifyIntegratedCommandsDeps(binPath, deps)
	restartHUDWithBinaryDeps(binPath, deps)
	return nil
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

func verifyAssetChecksum(assetBytes []byte, assetName, checksumBody string) error {
	sums := parseChecksums(checksumBody)
	expected, ok := sums[assetName]
	if !ok || expected == "" {
		return fmt.Errorf("checksum entry missing for %s", assetName)
	}
	actualBytes := sha256.Sum256(assetBytes)
	actual := hex.EncodeToString(actualBytes[:])
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", assetName, actual, expected)
	}
	return nil
}

func downloadBytes(client httpDoer, rawURL string, maxBytes int64) ([]byte, error) {
	if client == nil {
		return nil, fmt.Errorf("http client is nil")
	}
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
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	if int64(len(bodyBytes)) > maxBytes {
		return nil, fmt.Errorf("download exceeds %d byte limit", maxBytes)
	}
	return bodyBytes, nil
}

func fetchLatestRelease(deps lifecycleDeps) (githubRelease, error) {
	var rel githubRelease
	req, err := http.NewRequest("GET", deps.releaseAPI, nil)
	if err != nil {
		return rel, cli.Wrap(1, err, "creating release request")
	}
	req.Header.Set("User-Agent", "reta-cli")
	resp, err := deps.httpClient.Do(req)
	if err != nil {
		return rel, cli.Wrap(1, err, "checking latest release")
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		ui.StatusWarn(deps.stderr, "No published GitHub Releases found yet.")
		return rel, cli.Exit(1, "")
	}
	if resp.StatusCode != http.StatusOK {
		return rel, cli.Exit(1, "GitHub API returned status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxChecksumBytes)).Decode(&rel); err != nil {
		return rel, cli.Wrap(1, err, "parsing release metadata")
	}
	return rel, nil
}

func findReleaseAssetURLs(rel githubRelease, wantAsset string) (downloadURL, checksumURL string, err error) {
	for _, a := range rel.Assets {
		if a.Name == wantAsset {
			downloadURL = a.BrowserDownloadURL
		} else if a.Name == "checksums.txt" {
			checksumURL = a.BrowserDownloadURL
		}
	}
	if downloadURL == "" {
		return "", "", cli.Exit(1, "Release %s has no binary for %s.", rel.TagName, wantAsset)
	}
	if checksumURL == "" {
		return "", "", cli.Exit(1, "Release %s is missing checksums.txt.", rel.TagName)
	}
	return downloadURL, checksumURL, nil
}

func resolveCurrentExePath(deps lifecycleDeps) (string, error) {
	exePath, err := deps.executablePath()
	if err != nil {
		return "", cli.Wrap(1, err, "determining executable path")
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil {
		return resolved, nil
	}
	return exePath, nil
}

func updateFromReleaseWith(retaRoot string, deps lifecycleDeps) error {
	curVer := strings.TrimPrefix(strings.TrimPrefix(deps.currentVersion, "v"), "V")
	rel, err := fetchLatestRelease(deps)
	if err != nil {
		return err
	}

	latestVer := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v"), "V")
	if latestVer == "" {
		return cli.Exit(1, "Release metadata is missing tag_name.")
	}
	if curVer != "" && curVer != "unknown" && retasign.CompareSemver(curVer, latestVer) >= 0 {
		ui.StatusOK(deps.stdout, fmt.Sprintf("Already up to date (%s).", curVer))
		if baseErr := deps.ensureBaseMK(retaRoot); baseErr != nil {
			ui.StatusWarn(deps.stdout, fmt.Sprintf("failed to refresh base.mk: %v", baseErr))
		}
		return nil
	}

	wantAsset := assetNameFor(deps.goos, deps.goarch)
	downloadURL, checksumURL, err := findReleaseAssetURLs(rel, wantAsset)
	if err != nil {
		return err
	}

	palette := ui.Colors()
	fmt.Fprintf(deps.stdout, "%sDownloading %s (%s)...%s\n", palette.Cyan, rel.TagName, wantAsset, palette.Reset)
	checksumBytes, err := downloadBytes(deps.httpClient, checksumURL, maxChecksumBytes)
	if err != nil {
		return cli.Wrap(1, err, "downloading checksums")
	}
	binBytes, err := downloadBytes(deps.httpClient, downloadURL, maxBinarySizeBytes)
	if err != nil {
		return cli.Wrap(1, err, "downloading binary %s", wantAsset)
	}
	if err := verifyAssetChecksum(binBytes, wantAsset, string(checksumBytes)); err != nil {
		return cli.Wrap(1, err, "verifying checksum")
	}

	exePath, err := resolveCurrentExePath(deps)
	if err != nil {
		return err
	}
	if err := replaceBinary(exePath, binBytes); err != nil {
		return cli.Wrap(1, err, "replacing %s", exePath)
	}

	ui.StatusOK(deps.stdout, fmt.Sprintf("Updated reta: %s -> %s", curVer, latestVer))
	refreshAssetsWithBinaryDeps(exePath, retaRoot, deps)
	verifyIntegratedCommandsDeps(exePath, deps)
	restartHUDWithBinaryDeps(exePath, deps)
	return nil
}

func parseUpdateArgs(args []string) (updateOptions, error) {
	parser := cli.NewParser()
	var opts updateOptions
	parser.Bool(&opts.shouldForceBinary, "binary", "")
	parser.Bool(&opts.isPullOnly, "pull", "")
	parser.Bool(&opts.isLocalReinstall, "local", "")
	parser.Bool(&opts.isLocalReinstall, "install", "")
	parser.Bool(&opts.shouldShowHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return opts, err
	}
	if len(pos) > 0 {
		opts.subTarget = pos[0]
	}
	return opts, nil
}

func runUpdateWith(args []string, deps lifecycleDeps) error {
	opts, err := parseUpdateArgs(args)
	if err != nil {
		return err
	}
	if opts.shouldShowHelp {
		fmt.Fprintln(deps.stdout, "Usage: reta update [--binary] [--pull] [--local|--install]")
		fmt.Fprintln(deps.stdout, "")
		fmt.Fprintln(deps.stdout, "Pull latest changes in ~/.reta (git install) and run installer, or update from releases.")
		fmt.Fprintln(deps.stdout, "  --binary    Force update from prebuilt GitHub release binary")
		fmt.Fprintln(deps.stdout, "  --pull      Only pull git changes without running installer")
		fmt.Fprintln(deps.stdout, "  --local     Run local installer/rebuild without git pull")
		return nil
	}

	palette := ui.Colors()
	fmt.Fprintf(deps.stdout, "%sreta update%s\n\n", palette.Bold, palette.Reset)

	if opts.isLocalReinstall || opts.subTarget == "install" {
		binPath, localErr := localReinstallActionWith(deps)
		if localErr != nil {
			return localErr
		}
		verifyIntegratedCommandsDeps(binPath, deps)
		restartHUDWithBinaryDeps(binPath, deps)
		return nil
	}

	retaRoot, err := deps.retaRoot()
	if err != nil {
		return cli.Wrap(1, err, "resolving reta root")
	}
	if !opts.shouldForceBinary {
		if info, statErr := os.Stat(filepath.Join(retaRoot, ".git")); statErr == nil && info.IsDir() {
			return updateFromGitRepoWith(retaRoot, opts.isPullOnly, deps)
		}
	}
	return updateFromReleaseWith(retaRoot, deps)
}

// RunUpdate updates reta.
func RunUpdate(args []string) error {
	return runUpdateWith(args, defaultLifecycleDeps())
}

func isRetaManagedSymlink(targetBin, retaRoot string) (bool, string) {
	rawLink, err := os.Readlink(targetBin)
	if err != nil {
		return false, ""
	}
	if !filepath.IsAbs(rawLink) {
		rawLink = filepath.Join(filepath.Dir(targetBin), rawLink)
	}
	if paths.IsWithinDir(retaRoot, rawLink, true) {
		return true, rawLink
	}
	resolvedLink, linkErr := filepath.EvalSymlinks(targetBin)
	if linkErr != nil || resolvedLink == "" {
		return false, rawLink
	}
	resolvedRoot, rootErr := filepath.EvalSymlinks(retaRoot)
	if rootErr == nil && paths.IsWithinDir(resolvedRoot, resolvedLink, true) {
		return true, resolvedLink
	}
	return paths.IsWithinDir(retaRoot, resolvedLink, true), resolvedLink
}

func parseUninstallArgs(args []string) (uninstallOptions, error) {
	parser := cli.NewParser()
	var opts uninstallOptions
	parser.Bool(&opts.shouldKeepSource, "keep", "")
	parser.Bool(&opts.shouldKeepSource, "keep-source", "")
	parser.Bool(&opts.shouldAssumeYes, "yes", "y")
	parser.Bool(&opts.showHelp, "help", "h")

	if _, err := parser.Parse(args); err != nil {
		return opts, err
	}
	return opts, nil
}

func removeWindowsBinary(deps lifecycleDeps) {
	binPath := filepath.Join(deps.windowsBinDir(), "reta.exe")
	if _, err := os.Stat(binPath); err != nil {
		return
	}
	rmErr := os.Remove(binPath)
	if rmErr == nil {
		ui.StatusOK(deps.stdout, fmt.Sprintf("removed %s", binPath))
		return
	}
	oldPath := binPath + ".old"
	_ = os.Remove(oldPath)
	if rErr := os.Rename(binPath, oldPath); rErr == nil {
		ui.StatusWarn(deps.stdout, fmt.Sprintf("%s is in use; renamed to %s (delete after closing terminal)", binPath, oldPath))
		return
	}
	ui.StatusWarn(deps.stdout, fmt.Sprintf("Could not remove %s (%v); delete it manually", binPath, rmErr))
}

func removeUnixBinary(retaRoot string, deps lifecycleDeps) {
	targetBin, binErr := deps.localBinFile()
	if binErr != nil {
		return
	}
	fi, err := os.Lstat(targetBin)
	if err != nil {
		ui.PrintDim(deps.stdout, fmt.Sprintf("%s not found (nothing to remove)", targetBin))
		return
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		isManaged, targetDesc := isRetaManagedSymlink(targetBin, retaRoot)
		if !isManaged {
			ui.StatusWarn(deps.stdout, fmt.Sprintf("%s points to %s, leaving it alone", targetBin, targetDesc))
			return
		}
	} else if !fi.Mode().IsRegular() {
		return
	}
	if rmErr := os.Remove(targetBin); rmErr != nil {
		ui.StatusWarn(deps.stdout, fmt.Sprintf("could not remove %s: %v", targetBin, rmErr))
		return
	}
	ui.StatusOK(deps.stdout, fmt.Sprintf("removed %s", targetBin))
}

func removeUnixCompletions(deps lifecycleDeps) {
	var completions []string
	if bashComp, err := deps.bashCompletionFile(); err == nil {
		completions = append(completions, bashComp)
	}
	if zshComp, err := deps.zshCompletionFile(); err == nil {
		completions = append(completions, zshComp)
	}
	for _, comp := range completions {
		if _, err := os.Lstat(comp); err != nil {
			continue
		}
		if rmErr := os.Remove(comp); rmErr != nil {
			ui.StatusWarn(deps.stdout, fmt.Sprintf("could not remove %s: %v", comp, rmErr))
		} else {
			ui.StatusOK(deps.stdout, fmt.Sprintf("removed %s", comp))
		}
	}
}

func removeRetaRootDir(retaRoot string, shouldAssumeYes bool, deps lifecycleDeps) error {
	if cacheDir, err := deps.cacheDir(); err == nil {
		if rmErr := os.RemoveAll(cacheDir); rmErr != nil {
			ui.StatusWarn(deps.stdout, fmt.Sprintf("could not remove cache %s: %v", cacheDir, rmErr))
		}
	}

	fi, err := os.Lstat(retaRoot)
	if err != nil {
		ui.PrintDim(deps.stdout, fmt.Sprintf("%s not found", retaRoot))
		return nil
	}

	if fi.Mode()&os.ModeSymlink != 0 {
		target, linkErr := os.Readlink(retaRoot)
		if linkErr != nil {
			target = "(unknown)"
		}
		ui.StatusOK(deps.stdout, fmt.Sprintf("%s is a symlink -> %s", retaRoot, target))
		if rmErr := os.Remove(retaRoot); rmErr != nil {
			return cli.Wrap(1, rmErr, "removing symlink %s", retaRoot)
		}
		ui.StatusOK(deps.stdout, "removed symlink (source directory kept intact)")
		return nil
	}

	_, hasBin := os.Stat(filepath.Join(retaRoot, "bin", "reta"))
	_, hasBaseMK := os.Stat(filepath.Join(retaRoot, "lib", "base.mk"))
	if hasBin != nil && hasBaseMK != nil {
		return cli.Exit(1, "%s does not look like a reta installation.", retaRoot)
	}

	if !shouldAssumeYes {
		fmt.Fprintf(deps.stdout, "\nAbout to delete: %s\n", retaRoot)
		if !deps.confirm(deps.stdout, "Continue? [y/N] ") {
			ui.PrintDim(deps.stdout, "Cancelled.")
			return nil
		}
	}

	if err := os.RemoveAll(retaRoot); err != nil {
		return cli.Wrap(1, err, "removing %s", retaRoot)
	}
	ui.StatusOK(deps.stdout, fmt.Sprintf("removed %s", retaRoot))
	return nil
}

func runUninstallWith(args []string, deps lifecycleDeps) error {
	opts, err := parseUninstallArgs(args)
	if err != nil {
		return err
	}
	if opts.showHelp {
		fmt.Fprintln(deps.stdout, "Usage: reta uninstall [--keep] [-y]")
		fmt.Fprintln(deps.stdout, "")
		fmt.Fprintln(deps.stdout, "  --keep       Remove only the PATH binary/symlink; keep ~/.reta")
		fmt.Fprintln(deps.stdout, "  -y, --yes    Skip confirmation prompts")
		return nil
	}

	retaRoot, err := deps.retaRoot()
	if err != nil {
		return cli.Wrap(1, err, "resolving reta root")
	}

	fmt.Fprintln(deps.stdout, "reta uninstall")
	fmt.Fprintln(deps.stdout, "")

	if deps.goos == "windows" {
		removeWindowsBinary(deps)
	} else {
		removeUnixBinary(retaRoot, deps)
		removeUnixCompletions(deps)
	}

	if opts.shouldKeepSource {
		ui.StatusOK(deps.stdout, fmt.Sprintf("kept %s (--keep)", retaRoot))
		return nil
	}

	return removeRetaRootDir(retaRoot, opts.shouldAssumeYes, deps)
}

// RunUninstall removes reta.
func RunUninstall(args []string) error {
	return runUninstallWith(args, defaultLifecycleDeps())
}
