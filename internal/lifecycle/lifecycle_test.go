package lifecycle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestExpectedAssetName(t *testing.T) {
	got := expectedAssetName()
	wantPrefix := "reta-" + runtime.GOOS + "-" + runtime.GOARCH
	if !strings.HasPrefix(got, wantPrefix) {
		t.Fatalf("expectedAssetName() = %q, want prefix %q", got, wantPrefix)
	}
	if runtime.GOOS == "windows" && !strings.HasSuffix(got, ".exe") {
		t.Fatalf("expected .exe suffix on Windows, got %q", got)
	}
	if runtime.GOOS != "windows" && strings.HasSuffix(got, ".exe") {
		t.Fatalf("did not expect .exe suffix on %s, got %q", runtime.GOOS, got)
	}
}

func TestReplaceBinary(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "reta")
	if runtime.GOOS == "windows" {
		exePath += ".exe"
	}
	testutil.WriteFile(t, exePath, "old-binary")
	if err := os.Chmod(exePath, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := replaceBinary(exePath, []byte("new-binary")); err != nil {
		t.Fatalf("replaceBinary failed: %v", err)
	}
	if got := testutil.ReadFile(t, exePath); got != "new-binary" {
		t.Fatalf("binary content = %q, want new-binary", got)
	}
	testutil.AssertFileNotExists(t, exePath+".new")
}

func TestRunUpdateAndUninstallFlags(t *testing.T) {
	testutil.SilenceStdio(t)

	cases := []struct {
		name string
		fn   func([]string) error
		args []string
		code int
	}{
		{"update_help", RunUpdate, []string{"--help"}, 0},
		{"update_bad_flag", RunUpdate, []string{"--bad-flag"}, 2},
		{"uninstall_help", RunUninstall, []string{"--help"}, 0},
		{"uninstall_bad_flag", RunUninstall, []string{"--bad-flag"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, tc.fn(tc.args), tc.code)
		})
	}
}

func setupFakeUninstallEnv(t *testing.T) (home, retaRoot, binPath string) {
	t.Helper()
	home = testutil.SetupEnv(t)
	retaRoot = filepath.Join(home, ".reta")
	if runtime.GOOS == "windows" {
		binPath = filepath.Join(home, "AppData", "Local", "reta", "bin", "reta.exe")
	} else {
		binPath = filepath.Join(home, ".local", "bin", "reta")
	}
	testutil.WriteFile(t, binPath, "bin")
	if err := os.Chmod(binPath, 0o755); err != nil {
		t.Fatal(err)
	}
	return home, retaRoot, binPath
}

func TestRunUninstallKeepAndFull(t *testing.T) {
	home, retaRoot, binPath := setupFakeUninstallEnv(t)
	testutil.WriteFile(t, filepath.Join(retaRoot, "lib", "base.mk"), "help:\n")

	testutil.AssertExitCode(t, RunUninstall([]string{"--keep"}), 0)
	testutil.AssertFileNotExists(t, binPath)
	testutil.AssertFileExists(t, retaRoot)

	cacheDir := filepath.Join(home, ".cache", "reta")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, RunUninstall([]string{"-y"}), 0)
	testutil.AssertFileNotExists(t, retaRoot)
	testutil.AssertFileNotExists(t, cacheDir)
}

func TestRunUninstallSafetyAndSymlink(t *testing.T) {
	_, retaRoot, _ := setupFakeUninstallEnv(t)
	if err := os.MkdirAll(retaRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, RunUninstall([]string{"-y"}), 1)
	testutil.AssertFileExists(t, retaRoot)
	_ = os.RemoveAll(retaRoot)

	realSrc := t.TempDir()
	marker := testutil.WriteFile(t, filepath.Join(realSrc, "keep.txt"), "keep")
	if err := os.Symlink(realSrc, retaRoot); err != nil {
		t.Skipf("symlink creation not permitted: %v", err)
	}

	testutil.AssertExitCode(t, RunUninstall([]string{"-y"}), 0)
	if _, err := os.Lstat(retaRoot); !os.IsNotExist(err) {
		t.Fatal("expected symlink ~/.reta to be removed")
	}
	testutil.AssertFileExists(t, marker)
}

func TestRunUninstallDeclinePromptAndExternalSymlink(t *testing.T) {
	home, retaRoot, binPath := setupFakeUninstallEnv(t)
	testutil.WriteFile(t, filepath.Join(retaRoot, "lib", "base.mk"), "help:\n")

	if runtime.GOOS != "windows" {
		_ = os.Remove(binPath)
		extBin := testutil.WriteFile(t, filepath.Join(home, "external-reta"), "other")
		if err := os.Chmod(extBin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(extBin, binPath); err == nil {
			testutil.FeedStdin(t, "n\n")
			testutil.AssertExitCode(t, RunUninstall(nil), 0)
			if _, statErr := os.Lstat(binPath); statErr != nil {
				t.Fatal("external symlink not pointing to ~/.reta must be left untouched")
			}
			testutil.AssertFileExists(t, retaRoot)
			return
		}
	}

	testutil.FeedStdin(t, "n\n")
	testutil.AssertExitCode(t, RunUninstall(nil), 0)
	testutil.AssertFileExists(t, retaRoot)
}

func TestUpdateFromGitRepoLocal(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := testutil.SetupEnv(t)

	upstream := filepath.Join(t.TempDir(), "upstream.git")
	testutil.RunGit(t, "", "init", "--bare", "-q", upstream)

	seed := t.TempDir()
	testutil.InitGitRepo(t, seed)
	testutil.WriteFile(t, filepath.Join(seed, "VERSION"), "0.3.0\n")
	testutil.RunGit(t, seed, "add", "VERSION")
	testutil.RunGit(t, seed, "commit", "-q", "-m", "init")
	testutil.RunGit(t, seed, "remote", "add", "origin", upstream)
	testutil.RunGit(t, seed, "push", "-q", "-u", "origin", "HEAD")

	retaRoot := filepath.Join(home, ".reta")
	testutil.RunGit(t, "", "clone", "-q", upstream, retaRoot)
	testutil.RunGit(t, retaRoot, "config", "user.email", "test@example.com")
	testutil.RunGit(t, retaRoot, "config", "user.name", "Test")

	testutil.AssertExitCode(t, RunUpdate([]string{"--pull"}), 0)

	testutil.WriteFile(t, filepath.Join(retaRoot, "VERSION"), "dirty\n")
	testutil.AssertExitCode(t, RunUpdate([]string{"--pull"}), 1)
}

func TestVerifyAssetChecksum(t *testing.T) {
	payload := []byte("release-binary-bytes")
	sumBytes := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sumBytes[:])

	cases := []struct {
		name      string
		asset     string
		checksums string
		wantErr   bool
	}{
		{"valid_standard", "reta-linux-amd64", hexSum + "  reta-linux-amd64\n", false},
		{"valid_binary_star", "reta-windows-amd64.exe", strings.ToUpper(hexSum) + " *reta-windows-amd64.exe\n", false},
		{"hash_mismatch", "reta-linux-amd64", strings.Repeat("0", 64) + "  reta-linux-amd64\n", true},
		{"missing_asset", "reta-linux-amd64", hexSum + "  other-file\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyAssetChecksum(payload, tc.asset, tc.checksums)
			if (err != nil) != tc.wantErr {
				t.Fatalf("verifyAssetChecksum() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestIsRetaManagedSymlinkSafety(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test skipped on Windows")
	}
	home := t.TempDir()
	retaRoot := filepath.Join(home, ".reta")
	otherRoot := filepath.Join(home, ".reta-other")
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}

	otherTarget := testutil.WriteFile(t, filepath.Join(otherRoot, "bin", "reta"), "other")
	prefixLink := filepath.Join(binDir, "reta-prefix")
	if err := os.Symlink(otherTarget, prefixLink); err != nil {
		t.Fatal(err)
	}
	if ok, _ := isRetaManagedSymlink(prefixLink, retaRoot); ok {
		t.Fatal("prefix-similar directory must not be treated as managed")
	}

	brokenExternal := filepath.Join(binDir, "reta-broken-ext")
	if err := os.Symlink(filepath.Join(home, "nonexistent", "reta"), brokenExternal); err != nil {
		t.Fatal(err)
	}
	if ok, _ := isRetaManagedSymlink(brokenExternal, retaRoot); ok {
		t.Fatal("broken unrelated symlink must not be treated as managed")
	}

	brokenReta := filepath.Join(binDir, "reta-broken-reta")
	if err := os.Symlink(filepath.Join(retaRoot, "bin", "reta"), brokenReta); err != nil {
		t.Fatal(err)
	}
	if ok, _ := isRetaManagedSymlink(brokenReta, retaRoot); !ok {
		t.Fatal("broken symlink inside ~/.reta must be treated as managed")
	}
}

func TestTargetInstallBinary(t *testing.T) {
	got, err := targetInstallBinary()
	if err != nil {
		t.Fatalf("targetInstallBinary failed: %v", err)
	}
	if runtime.GOOS == "windows" && !strings.HasSuffix(got, "reta.exe") {
		t.Fatalf("expected .exe target on Windows, got %q", got)
	}
	if runtime.GOOS != "windows" && !strings.HasSuffix(got, filepath.Join(".local", "bin", "reta")) {
		t.Fatalf("unexpected Unix target path: %q", got)
	}
}

func TestDownloadBytesAndWithinRoot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "reta-cli" {
			http.Error(w, "missing user-agent", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("payload"))
		case "/big":
			_, _ = w.Write([]byte("0123456789"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := srv.Client()
	got, err := downloadBytes(client, srv.URL+"/ok", 64)
	if err != nil || string(got) != "payload" {
		t.Fatalf("downloadBytes(/ok) = (%q, %v), want (\"payload\", nil)", string(got), err)
	}
	if _, err := downloadBytes(client, srv.URL+"/missing", 64); err == nil {
		t.Fatal("expected HTTP 404 error")
	}
	if _, err := downloadBytes(client, srv.URL+"/big", 5); err == nil {
		t.Fatal("expected size limit error")
	}
	if _, err := downloadBytes(client, "://bad-url", 64); err == nil {
		t.Fatal("expected invalid URL error")
	}

	sums := parseChecksums("\r\nmalformed\nABCD  *reta-linux-amd64\n")
	if sums["reta-linux-amd64"] != "abcd" || len(sums) != 1 {
		t.Fatalf("parseChecksums() = %v", sums)
	}

	if err := installBuiltBinary(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "reta")); err == nil {
		t.Fatal("expected installBuiltBinary on missing source to fail")
	}
}

func newReleaseTestDeps(t *testing.T, retaRoot, exePath string) (lifecycleDeps, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdoutBuf, stderrBuf bytes.Buffer
	deps := defaultLifecycleDeps()
	deps.stdout = &stdoutBuf
	deps.stderr = &stderrBuf
	deps.goos = "linux"
	deps.goarch = "amd64"
	deps.currentVersion = "0.5.0"
	deps.retaRoot = func() (string, error) { return retaRoot, nil }
	deps.executablePath = func() (string, error) { return exePath, nil }
	deps.hudEnabled = func() bool { return false }
	deps.isWatcherRunning = func() bool { return false }
	deps.ensureBaseMK = func(string) error { return nil }
	deps.runCmd = func(string, []string, io.Writer, io.Writer, string, ...string) error { return nil }
	return deps, &stdoutBuf, &stderrBuf
}

func TestUpdateFromReleaseFlows(t *testing.T) {
	testutil.SilenceStdio(t)

	newBin := []byte("new-release-binary")
	sumBytes := sha256.Sum256(newBin)
	validSums := hex.EncodeToString(sumBytes[:]) + "  reta-linux-amd64\n"

	var mode string
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			switch mode {
			case "not_found":
				http.NotFound(w, r)
			case "server_err":
				http.Error(w, "boom", http.StatusInternalServerError)
			case "bad_json":
				_, _ = w.Write([]byte("{bad"))
			case "empty_tag":
				_ = json.NewEncoder(w).Encode(githubRelease{TagName: ""})
			case "same_ver":
				_ = json.NewEncoder(w).Encode(githubRelease{TagName: "v0.5.0"})
			case "missing_asset":
				_ = json.NewEncoder(w).Encode(githubRelease{TagName: "v0.6.0"})
			case "missing_sums":
				_ = json.NewEncoder(w).Encode(githubRelease{
					TagName: "v0.6.0",
					Assets: []struct {
						Name               string `json:"name"`
						BrowserDownloadURL string `json:"browser_download_url"`
					}{
						{Name: "reta-linux-amd64", BrowserDownloadURL: srvURL + "/bin"},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(githubRelease{
					TagName: "v0.6.0",
					Assets: []struct {
						Name               string `json:"name"`
						BrowserDownloadURL string `json:"browser_download_url"`
					}{
						{Name: "reta-linux-amd64", BrowserDownloadURL: srvURL + "/bin"},
						{Name: "checksums.txt", BrowserDownloadURL: srvURL + "/sums"},
					},
				})
			}
		case "/sums":
			if mode == "bad_sum" {
				_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  reta-linux-amd64\n"))
				return
			}
			_, _ = w.Write([]byte(validSums))
		case "/bin":
			_, _ = w.Write(newBin)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	retaRoot := t.TempDir()
	exePath := testutil.WriteFile(t, filepath.Join(t.TempDir(), "reta"), "old-binary")

	errCases := []string{"not_found", "server_err", "bad_json", "empty_tag", "missing_asset", "missing_sums", "bad_sum"}
	for _, m := range errCases {
		t.Run("error/"+m, func(t *testing.T) {
			mode = m
			deps, _, _ := newReleaseTestDeps(t, retaRoot, exePath)
			deps.httpClient = srv.Client()
			deps.releaseAPI = srvURL + "/latest"
			err := updateFromReleaseWith(retaRoot, deps)
			var exitErr *cli.ExitError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Fatalf("mode=%q: got %v, want ExitError code 1", m, err)
			}
		})
	}

	mode = "same_ver"
	depsUpToDate, outSame, _ := newReleaseTestDeps(t, retaRoot, exePath)
	depsUpToDate.httpClient = srv.Client()
	depsUpToDate.releaseAPI = srvURL + "/latest"
	refreshedBaseMK := false
	depsUpToDate.ensureBaseMK = func(string) error {
		refreshedBaseMK = true
		return nil
	}
	testutil.AssertExitCode(t, updateFromReleaseWith(retaRoot, depsUpToDate), 0)
	if !refreshedBaseMK {
		t.Fatal("expected ensureBaseMK called when already up to date")
	}
	testutil.AssertContains(t, outSame.String(), "Already up to date")

	mode = "ok"
	depsOK, outOK, _ := newReleaseTestDeps(t, retaRoot, exePath)
	depsOK.httpClient = srv.Client()
	depsOK.releaseAPI = srvURL + "/latest"
	depsOK.hudEnabled = func() bool { return true }
	depsOK.isWatcherRunning = func() bool { return true }
	stoppedHUD := false
	depsOK.stopBackgroundWatch = func() (bool, int, error) {
		stoppedHUD = true
		return true, 4242, nil
	}
	var ranCmds []string
	depsOK.runCmd = func(_ string, _ []string, _, _ io.Writer, name string, args ...string) error {
		ranCmds = append(ranCmds, fmt.Sprintf("%s %s", name, strings.Join(args, " ")))
		return nil
	}

	testutil.AssertExitCode(t, runUpdateWith([]string{"--binary"}, depsOK), 0)
	if got := testutil.ReadFile(t, exePath); got != string(newBin) {
		t.Fatalf("updated binary = %q, want %q", got, string(newBin))
	}
	if !stoppedHUD {
		t.Fatal("expected running HUD watcher to be stopped before restart")
	}
	joinedCmds := strings.Join(ranCmds, "\n")
	testutil.AssertContains(t, joinedCmds, "doctor --fix")
	testutil.AssertContains(t, joinedCmds, "port --help")
	testutil.AssertContains(t, joinedCmds, "clean --help")
	testutil.AssertContains(t, joinedCmds, "export --help")
	testutil.AssertContains(t, joinedCmds, "apply --watch")
	testutil.AssertContains(t, outOK.String(), "Updated reta: 0.5.0 -> 0.6.0")
	testutil.AssertContains(t, outOK.String(), "Verified integrations (port, clean, export)")
}

func TestValidateLocalGoModReplaces(t *testing.T) {
	ws := t.TempDir()
	buildDir := filepath.Join(ws, "reta-toolkit")
	sysDir := filepath.Join(ws, "reta-system")
	testutil.WriteFile(t, filepath.Join(sysDir, "go.mod"), "module github.com/eraygdev/reta-system\n")
	testutil.WriteFile(t, filepath.Join(buildDir, "go.mod"), strings.Join([]string{
		"module github.com/eraygdev/reta-toolkit",
		"replace (",
		"\tgithub.com/eraygdev/reta-system => ../reta-system",
		"\tgithub.com/eraygdev/reta-export => ../reta-export",
		")",
	}, "\n"))

	err := validateLocalGoModReplaces(buildDir)
	testutil.AssertExitCode(t, err, 1)
	testutil.AssertContains(t, err.Error(), "reta-export")

	expDir := filepath.Join(ws, "reta-export")
	testutil.WriteFile(t, filepath.Join(expDir, "go.mod"), "module github.com/eraygdev/reta-export\n")
	if err := validateLocalGoModReplaces(buildDir); err != nil {
		t.Fatalf("expected nil after creating ../reta-export, got %v", err)
	}
}

func TestLocalReinstallAndWindowsUninstallPaths(t *testing.T) {
	testutil.SilenceStdio(t)

	retaRoot := t.TempDir()
	binDir := t.TempDir()
	targetBin := filepath.Join(binDir, "reta")
	deps, _, _ := newReleaseTestDeps(t, retaRoot, targetBin)
	deps.localBinFile = func() (string, error) { return targetBin, nil }

	deps.lookPath = func(string) (string, error) { return "", errors.New("go missing") }
	testutil.AssertExitCode(t, runUpdateWith([]string{"--local"}, deps), 1)

	if err := os.MkdirAll(filepath.Join(retaRoot, "cmd", "reta"), 0o755); err != nil {
		t.Fatal(err)
	}
	deps.lookPath = func(string) (string, error) { return "/usr/bin/go", nil }
	deps.runCmd = func(_ string, _ []string, _, _ io.Writer, name string, args ...string) error {
		if name == "go" && len(args) >= 5 && args[0] == "build" {
			return os.WriteFile(args[4], []byte("rebuilt-bin"), 0o755)
		}
		return nil
	}
	testutil.AssertExitCode(t, runUpdateWith([]string{"--local"}, deps), 0)
	if got := testutil.ReadFile(t, targetBin); got != "rebuilt-bin" {
		t.Fatalf("rebuilt binary = %q, want rebuilt-bin", got)
	}

	winBinDir := t.TempDir()
	winExe := testutil.WriteFile(t, filepath.Join(winBinDir, "reta.exe"), "win-old")
	winTmp := testutil.WriteFile(t, filepath.Join(winBinDir, "reta.exe.new"), "win-new")
	if err := installBuiltBinaryForOS("windows", winTmp, winExe); err != nil {
		t.Fatalf("installBuiltBinaryForOS(windows) failed: %v", err)
	}
	if got := testutil.ReadFile(t, winExe); got != "win-new" {
		t.Fatalf("winExe = %q, want win-new", got)
	}
	testutil.AssertFileNotExists(t, winExe+".old")

	winDeps, winOut, _ := newReleaseTestDeps(t, retaRoot, winExe)
	winDeps.goos = "windows"
	winDeps.windowsBinDir = func() string { return winBinDir }
	winDeps.cacheDir = func() (string, error) { return filepath.Join(t.TempDir(), "cache"), nil }
	testutil.AssertExitCode(t, runUninstallWith([]string{"--keep"}, winDeps), 0)
	testutil.AssertFileNotExists(t, winExe)
	testutil.AssertContains(t, winOut.String(), "removed")
}
