package apply

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	maxWatchClipboardBytes = 512 * 1024
	clipboardPollInterval  = 750 * time.Millisecond
	watchPingTimeout       = 350 * time.Millisecond
	maxAncestorDepth       = 24
	hudMarginPx            = 16

	hudSizeSmall  = "sm"
	hudSizeMedium = "md"
	hudSizeLarge  = "lg"

	hudSmallWidth  = 360
	hudSmallHeight = 195
	hudMedWidth    = 460
	hudMedHeight   = 240
	hudLargeWidth  = 580
	hudLargeHeight = 300

	hudPrefsFileName  = "hud_prefs.json"
	hudProfileDirName = "hud-profile"
)

type hudPrefs struct {
	Size string `json:"size"`
}

type watchStateFile struct {
	PID   int    `json:"pid"`
	Port  int    `json:"port"`
	Token string `json:"token"`
}

type monitorRect struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	IsPrimary bool `json:"is_primary"`
}

type watchCoordinator struct {
	mu           sync.Mutex
	state        *serverState
	port         int
	lastSeenHash string
}

// IsWatcherRunning checks active clipboard watcher.
func IsWatcherRunning() bool {
	statePath, err := paths.WatchStateFile()
	if err != nil {
		return false
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return false
	}
	var st watchStateFile
	if err := json.Unmarshal(raw, &st); err != nil || st.Port <= 0 || st.Token == "" {
		return false
	}
	client := &http.Client{Timeout: watchPingTimeout}
	pingURL := fmt.Sprintf("http://127.0.0.1:%d/api/ping?token=%s", st.Port, st.Token)
	resp, err := client.Get(pingURL)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// LooksLikeEditMarkdown filters non-code clipboard text.
func LooksLikeEditMarkdown(text string) bool {
	if len(text) == 0 || len(text) > maxWatchClipboardBytes {
		return false
	}
	if strings.Contains(text, "```") || strings.Contains(text, "~~~") {
		return true
	}
	if strings.Contains(text, "<<<<<<<") && strings.Contains(text, ">>>>>>>") {
		return true
	}
	if strings.Contains(text, "--- ") && strings.Contains(text, "+++ ") && strings.Contains(text, "@@") {
		return true
	}
	return false
}

// FindRetaRootFromDir walks upward for .retasign.
func FindRetaRootFromDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	cur := paths.ResolveAbs(trimmed)
	for depth := 0; depth < maxAncestorDepth; depth++ {
		if retasign.ReadSignatureID(cur) != "" {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func hashClipboardText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func hudDimensions(preset string) (width, height int) {
	switch preset {
	case hudSizeSmall:
		return hudSmallWidth, hudSmallHeight
	case hudSizeLarge:
		return hudLargeWidth, hudLargeHeight
	default:
		return hudMedWidth, hudMedHeight
	}
}

func loadHUDSizePref() string {
	cacheDir, err := paths.CacheDir()
	if err != nil {
		return hudSizeMedium
	}
	raw, err := os.ReadFile(filepath.Join(cacheDir, hudPrefsFileName))
	if err != nil {
		return hudSizeMedium
	}
	var prefs hudPrefs
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return hudSizeMedium
	}
	switch prefs.Size {
	case hudSizeSmall, hudSizeMedium, hudSizeLarge:
		return prefs.Size
	default:
		return hudSizeMedium
	}
}

func saveHUDSizePref(size string) {
	switch size {
	case hudSizeSmall, hudSizeMedium, hudSizeLarge:
	default:
		return
	}
	cacheDir, err := paths.CacheDir()
	if err != nil {
		return
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return
	}
	encoded, err := json.Marshal(hudPrefs{Size: size})
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(cacheDir, hudPrefsFileName), encoded, 0o600)
}

func selectMonitorRect(monitors []monitorRect, pref int) (monitorRect, bool) {
	if len(monitors) == 0 {
		return monitorRect{}, false
	}
	ordered := make([]monitorRect, len(monitors))
	copy(ordered, monitors)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].X != ordered[j].X {
			return ordered[i].X < ordered[j].X
		}
		return ordered[i].Y < ordered[j].Y
	})
	primaryIdx := 0
	for i, m := range ordered {
		if m.IsPrimary {
			primaryIdx = i
			break
		}
	}
	targetIdx := primaryIdx + pref
	if targetIdx < 0 || targetIdx >= len(ordered) {
		targetIdx = primaryIdx
	}
	return ordered[targetIdx], true
}

func computeHUDPosition(mon monitorRect, width, height int) (x, y int) {
	x = mon.X + mon.Width - width - hudMarginPx
	y = mon.Y + hudMarginPx
	if x < mon.X {
		x = mon.X
	}
	if y < mon.Y {
		y = mon.Y
	}
	return x, y
}

func findOpenRetaProjects() []string {
	dirs := findOpenTerminalDirs()
	seen := make(map[string]bool)
	var projects []string
	for _, d := range dirs {
		root := FindRetaRootFromDir(d)
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		projects = append(projects, root)
	}
	sort.Strings(projects)
	return projects
}

func scoreWorkspaceAnalysis(res AnalyzeResult) int {
	score := res.Summary.Green*100 + res.Summary.Yellow*60 - res.Summary.Red*5
	for _, op := range res.Operations {
		if op.FileExists {
			score += 10
		}
		if op.Method == MethodNewFile && op.FilePath != "" {
			score += 30
		}
	}
	return score
}

func hasActionableMatch(res AnalyzeResult) bool {
	if res.Summary.Green > 0 || res.Summary.Yellow > 0 || res.Summary.Blue > 0 {
		return true
	}
	for _, op := range res.Operations {
		if (op.Kind == OpWriteFile || op.Kind == OpDeleteFile) && strings.TrimSpace(op.FilePath) != "" && !op.Blocked {
			return true
		}
	}
	return false
}

func selectBestProject(projects []string, rawOps []ParsedOp) (string, AnalyzeResult, bool) {
	var bestRoot string
	var bestRes AnalyzeResult
	bestScore := -1 << 30
	hasBest := false

	for _, root := range projects {
		res, err := AnalyzeWorkspace(root, rawOps)
		if err != nil {
			continue
		}
		if !hasActionableMatch(res) {
			continue
		}
		sc := scoreWorkspaceAnalysis(res)
		if !hasBest || sc > bestScore {
			bestRoot = root
			bestRes = res
			bestScore = sc
			hasBest = true
		}
	}
	return bestRoot, bestRes, hasBest
}

func (wc *watchCoordinator) handleClipboardUpdate() {
	if !config.HUDEnabled() {
		return
	}
	text, err := clip.ReadSystemClipboard()
	if err != nil || !LooksLikeEditMarkdown(text) {
		return
	}

	hash := hashClipboardText(text)
	wc.mu.Lock()
	if hash == wc.lastSeenHash {
		wc.mu.Unlock()
		return
	}
	wc.lastSeenHash = hash
	wc.mu.Unlock()

	projects := findOpenRetaProjects()
	if len(projects) == 0 {
		return
	}

	rawOps := ParseMarkdown(text)
	if len(rawOps) == 0 {
		return
	}

	bestRoot, _, ok := selectBestProject(projects, rawOps)
	if !ok {
		return
	}

	wc.state.Lock()
	if wc.state.DismissedHash == hash {
		wc.state.Unlock()
		return
	}
	wc.state.Root = bestRoot
	wc.state.Markdown = text
	wc.state.RawOps = rawOps
	wc.state.OpenProjects = projects
	isAlreadyOpen := time.Since(wc.state.LastHUDActive) < hudActiveGrace
	sizePreset := wc.state.HUDSizePreset
	wc.state.Unlock()

	if isAlreadyOpen {
		return
	}

	// Reset previous closed HUD session undo/redo.
	_ = ClearScopeHistory(ScopeHUD)
	hudURL := fmt.Sprintf("http://127.0.0.1:%d/hud?token=%s", wc.port, wc.state.Token)
	launchHUDWindow(hudURL, sizePreset)
}

func launchHUDWindow(hudURL, sizePreset string) {
	width, height := hudDimensions(sizePreset)
	monitors, canPosition := detectMonitorWorkAreas()
	hasPos := false
	var winX, winY int
	if canPosition {
		if targetMon, ok := selectMonitorRect(monitors, config.HUDMonitor()); ok {
			winX, winY = computeHUDPosition(targetMon, width, height)
			hasPos = true
		}
	}

	if browserBin := findChromiumBrowser(); browserBin != "" {
		args := []string{
			"--app=" + hudURL,
			fmt.Sprintf("--window-size=%d,%d", width, height),
		}
		if hasPos {
			args = append(args, fmt.Sprintf("--window-position=%d,%d", winX, winY))
		}
		// Isolated profile forces Chromium to honor window-position and window-size.
		if cacheDir, err := paths.CacheDir(); err == nil {
			profileDir := filepath.Join(cacheDir, hudProfileDirName)
			if mkErr := os.MkdirAll(profileDir, 0o755); mkErr == nil {
				args = append(args,
					"--user-data-dir="+profileDir,
					"--no-first-run",
					"--no-default-browser-check",
				)
			}
		}
		cmd := exec.Command(browserBin, args...)
		if err := cmd.Start(); err == nil {
			go func() {
				_ = cmd.Wait()
			}()
			return
		}
	}
	openBrowser(hudURL)
}

func findChromiumBrowser() string {
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"google-chrome",
			"chromium",
		}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		localApp := os.Getenv("LOCALAPPDATA")
		candidates = []string{
			"chrome.exe",
			"msedge.exe",
			"brave.exe",
			filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(localApp, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(localApp, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
		}
	default:
		candidates = []string{
			"google-chrome",
			"google-chrome-stable",
			"chromium",
			"chromium-browser",
			"microsoft-edge",
			"brave-browser",
		}
	}
	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		if filepath.IsAbs(cand) {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand
			}
			continue
		}
		if resolved, err := exec.LookPath(cand); err == nil {
			return resolved
		}
	}
	return ""
}

func writeWatchState(port int, token string) (string, error) {
	statePath, err := paths.WatchStateFile()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return "", fmt.Errorf("creating cache directory: %w", err)
	}
	encoded, err := json.Marshal(watchStateFile{
		PID:   os.Getpid(),
		Port:  port,
		Token: token,
	})
	if err != nil {
		return "", fmt.Errorf("encoding watch state: %w", err)
	}
	if err := os.WriteFile(statePath, encoded, 0o600); err != nil {
		return "", fmt.Errorf("writing %s: %w", statePath, err)
	}
	return statePath, nil
}

// RunWatch watches clipboard for open projects.
func RunWatch() error {
	if IsWatcherRunning() {
		ui.StatusOK(os.Stdout, "Clipboard watcher is already running.")
		return nil
	}

	token, err := GenerateSessionToken()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("binding local watcher server: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	statePath, err := writeWatchState(port, token)
	if err != nil {
		_ = listener.Close()
		return err
	}
	defer func() {
		_ = os.Remove(statePath)
	}()

	_ = ClearScopeHistory(ScopeHUD)
	state := &serverState{
		Port:          port,
		Token:         token,
		IsWatchMode:   true,
		HUDSizePreset: loadHUDSizePref(),
		ShutdownSig:   make(chan struct{}),
	}
	srv := &http.Server{
		Handler:      newServerMux(state),
		ReadTimeout:  serverReadTimeout,
		WriteTimeout: serverWriteTimeout,
	}
	go func() {
		if serveErr := srv.Serve(listener); serveErr != nil && serveErr != http.ErrServerClosed {
			fmt.Printf("Watcher server stopped: %v\n", serveErr)
		}
	}()
	defer func() {
		_ = srv.Close()
	}()

	ui.StatusOK(os.Stdout, fmt.Sprintf("Clipboard HUD watcher active on 127.0.0.1:%d (monitor: %d)", port, config.HUDMonitor()))
	ui.PrintDim(os.Stdout, "Triggers only when a .retasign project is open in a terminal. Press Ctrl+C to stop.")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	coord := &watchCoordinator{state: state, port: port}
	if clipText, clipErr := clip.ReadSystemClipboard(); clipErr == nil {
		coord.lastSeenHash = hashClipboardText(clipText)
	}

	return watchClipboardEvents(ctx, coord.handleClipboardUpdate)
}
