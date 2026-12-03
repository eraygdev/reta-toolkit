package apply

import (
	"embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
)

const (
	serverReadTimeout  = 15 * time.Second
	serverWriteTimeout = 15 * time.Second
	shutdownGraceDelay = 200 * time.Millisecond
	beaconCloseDelay   = 1500 * time.Millisecond
	hudActiveGrace     = 3 * time.Second
)

//go:embed web/index.html web/styles.css web/app.js web/hud.html web/hud.css web/hud.js
var webFS embed.FS

type serverState struct {
	sync.Mutex
	Root          string
	Token         string
	Markdown      string
	RawOps        []ParsedOp
	IsWatchMode   bool
	OpenProjects  []string
	DismissedHash string
	LastHUDActive time.Time
	HUDSizePreset string
	ShutdownSig   chan struct{}
	closeOnce     sync.Once
	closeTimer    *time.Timer
}

func (s *serverState) cancelPendingClose() {
	s.Lock()
	defer s.Unlock()
	if s.closeTimer != nil {
		s.closeTimer.Stop()
		s.closeTimer = nil
	}
}

func (s *serverState) scheduleClose(delay time.Duration) {
	s.Lock()
	defer s.Unlock()
	if s.closeTimer != nil {
		s.closeTimer.Stop()
	}
	s.closeTimer = time.AfterFunc(delay, func() {
		s.closeOnce.Do(func() {
			close(s.ShutdownSig)
		})
	})
}

func openBrowser(rawURL string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", rawURL).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	default:
		_ = exec.Command("xdg-open", rawURL).Start()
	}
}

// StartInteractiveUI starts local web UI.
func StartInteractiveUI(root, initialMarkdown string) error {
	token, err := GenerateSessionToken()
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("binding local server: %w", err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	state := &serverState{
		Root:        root,
		Token:       token,
		Markdown:    initialMarkdown,
		ShutdownSig: make(chan struct{}),
	}

	mux := newServerMux(state)

	srv := &http.Server{
		Handler:      mux,
		ReadTimeout:  serverReadTimeout,
		WriteTimeout: serverWriteTimeout,
	}

	go func() {
		if serveErr := srv.Serve(listener); serveErr != nil && serveErr != http.ErrServerClosed {
			fmt.Printf("Web server stopped: %v\n", serveErr)
		}
	}()

	appURL := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, token)
	fmt.Printf("Web UI running at: %s\n", appURL)
	openBrowser(appURL)

	<-state.ShutdownSig
	_ = srv.Close()
	return nil
}

func newServerMux(state *serverState) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", state.handleIndex)
	mux.HandleFunc("/hud", state.handleHUD)
	mux.HandleFunc("/styles.css", handleStaticAsset("web/styles.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/app.js", handleStaticAsset("web/app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("/hud.css", handleStaticAsset("web/hud.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/hud.js", handleStaticAsset("web/hud.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("/api/ping", state.handleAPIPing)
	mux.HandleFunc("/api/analyze", state.handleAPIAnalyze)
	mux.HandleFunc("/api/clipboard", state.handleAPIClipboard)
	mux.HandleFunc("/api/apply", state.handleAPIApply)
	mux.HandleFunc("/api/open", state.handleAPIOpen)
	mux.HandleFunc("/api/undo", state.handleAPIUndo)
	mux.HandleFunc("/api/close", state.handleAPIClose)
	mux.HandleFunc("/api/hud/state", state.handleAPIHUDState)
	mux.HandleFunc("/api/hud/project", state.handleAPIHUDProject)
	mux.HandleFunc("/api/hud/size", state.handleAPIHUDSize)
	mux.HandleFunc("/api/hud/open-full", state.handleAPIHUDOpenFull)
	mux.HandleFunc("/api/hud/dismiss", state.handleAPIHUDDismiss)
	return mux
}

func (s *serverState) checkToken(r *http.Request) bool {
	t := r.URL.Query().Get("token")
	if t == "" {
		t = r.Header.Get("X-Reta-Token")
	}
	return t == s.Token
}

func handleStaticAsset(assetPath, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := webFS.ReadFile(assetPath)
		if err != nil {
			http.Error(w, "Asset not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	}
}

func (s *serverState) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.cancelPendingClose()
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "UI template missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *serverState) handleAPIClipboard(w http.ResponseWriter, r *http.Request) {
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	clipText, err := clip.ReadSystemClipboard()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"markdown": clipText})
}

func (s *serverState) handleAPIAnalyze(w http.ResponseWriter, r *http.Request) {
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.cancelPendingClose()
	s.Lock()
	defer s.Unlock()

	if r.Method == http.MethodPost {
		var payload struct {
			Markdown string `json:"markdown"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.Markdown = payload.Markdown
	}

	rawOps := ParseMarkdown(s.Markdown)
	res, err := AnalyzeWorkspace(s.Root, rawOps)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.RawOps = rawOps

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"markdown": s.Markdown,
		"analysis": res,
	})
}

func (s *serverState) handleAPIApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.Lock()
	defer s.Unlock()

	var payload struct {
		Selected map[string]int `json:"selected"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	appliedIDs, err := ApplySelected(s.Root, s.RawOps, payload.Selected)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	res, analyzeErr := AnalyzeWorkspace(s.Root, s.RawOps)
	if analyzeErr != nil {
		http.Error(w, analyzeErr.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"applied_count": len(appliedIDs),
		"applied_ids":   appliedIDs,
		"analysis":      res,
	})
}

func (s *serverState) handleAPIUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.Lock()
	defer s.Unlock()

	count, err := UndoLatest(s.Root)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res, analyzeErr := AnalyzeWorkspace(s.Root, s.RawOps)
	if analyzeErr != nil {
		http.Error(w, analyzeErr.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"restored_count": count,
		"analysis":       res,
	})
}

func (s *serverState) handleAPIOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	var payload struct {
		Path string `json:"path"`
		Line int    `json:"line"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	outcome, err := openFileInEditor(s.Root, payload.Path, payload.Line)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(outcome)
}

func (s *serverState) handleAPIClose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"closed"}`))
	if s.IsWatchMode {
		return
	}
	delay := shutdownGraceDelay
	if r.URL.Query().Get("beacon") == "1" {
		delay = beaconCloseDelay
	}
	s.scheduleClose(delay)
}

func (s *serverState) handleHUD(w http.ResponseWriter, r *http.Request) {
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	data, err := webFS.ReadFile("web/hud.html")
	if err != nil {
		http.Error(w, "HUD template missing", http.StatusInternalServerError)
		return
	}
	s.Lock()
	s.LastHUDActive = time.Now()
	s.Unlock()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *serverState) handleAPIPing(w http.ResponseWriter, r *http.Request) {
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *serverState) handleAPIHUDState(w http.ResponseWriter, r *http.Request) {
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.Lock()
	s.LastHUDActive = time.Now()
	root := s.Root
	openProjects := append([]string(nil), s.OpenProjects...)
	rawOps := append([]ParsedOp(nil), s.RawOps...)
	sizePreset := s.HUDSizePreset
	s.Unlock()

	res, err := AnalyzeWorkspace(root, rawOps)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	type projectItem struct {
		Root string `json:"root"`
		Name string `json:"name"`
	}
	projItems := make([]projectItem, 0, len(openProjects))
	for _, p := range openProjects {
		projItems = append(projItems, projectItem{Root: p, Name: filepath.Base(p)})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"root":          root,
		"project_name":  filepath.Base(root),
		"open_projects": projItems,
		"size_preset":   sizePreset,
		"analysis":      res,
	})
}

func (s *serverState) handleAPIHUDProject(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	var payload struct {
		Root string `json:"root"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resolved := paths.ResolveAbs(payload.Root)
	if err := retasign.RequireSignature(resolved); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.Lock()
	s.Root = resolved
	rawOps := append([]ParsedOp(nil), s.RawOps...)
	s.Unlock()

	res, err := AnalyzeWorkspace(resolved, rawOps)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"root":         resolved,
		"project_name": filepath.Base(resolved),
		"analysis":     res,
	})
}

func (s *serverState) handleAPIHUDSize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	var payload struct {
		Size string `json:"size"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch payload.Size {
	case hudSizeSmall, hudSizeMedium, hudSizeLarge:
	default:
		http.Error(w, "invalid size preset", http.StatusBadRequest)
		return
	}
	s.Lock()
	s.HUDSizePreset = payload.Size
	s.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *serverState) handleAPIHUDOpenFull(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	fullURL := fmt.Sprintf("http://%s/?token=%s", r.Host, s.Token)
	openBrowser(fullURL)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *serverState) handleAPIHUDDismiss(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkToken(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.Lock()
	s.DismissedHash = hashClipboardText(s.Markdown)
	s.LastHUDActive = time.Time{}
	s.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}
