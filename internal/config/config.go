package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

// DefaultSearchDepth limits project search depth.
const DefaultSearchDepth = 4

// DefaultAgentsFile names default agent file.
const DefaultAgentsFile = "AGENTS.md"

// DefaultEditor names default editor URI scheme.
const DefaultEditor = "code"

const (
	// SettingOn enables toggleable settings.
	SettingOn = "on"
	// SettingOff disables toggleable settings.
	SettingOff = "off"
	// HUDBrowserAuto selects available HUD browser.
	HUDBrowserAuto = "auto"
	// HUDBrowserDefault opens system default browser.
	HUDBrowserDefault = "default"
	// HUDBrowserChrome selects Chromium-based HUD window.
	HUDBrowserChrome = "chrome"
	// HUDBrowserFirefox selects Firefox HUD window.
	HUDBrowserFirefox = "firefox"
	// HUDBrowserSafari selects Safari HUD window.
	HUDBrowserSafari = "safari"

	// DefaultHUD disables HUD by default.
	DefaultHUD = SettingOff
	// DefaultHUDMonitor targets primary display.
	DefaultHUDMonitor = "0"
	// DefaultHUDBrowser selects HUD browser strategy.
	DefaultHUDBrowser = HUDBrowserAuto

	keyAgentsFile     = "agents-file"
	keyAgentsTemplate = "agents-template"
	keyEditor         = "editor"
	keyHints          = "hints"
	keyHUD            = "hud"
	keyHUDBrowser     = "hud-browser"
	keyHUDMonitor     = "hud-monitor"
	keyLearn          = "learn"
	keySearchDepth    = "search-depth"
)

var defaults = map[string]string{
	keyAgentsFile:     DefaultAgentsFile,
	keyAgentsTemplate: "",
	keyEditor:         DefaultEditor,
	keyHints:          SettingOn,
	keyHUD:            DefaultHUD,
	keyHUDBrowser:     DefaultHUDBrowser,
	keyHUDMonitor:     DefaultHUDMonitor,
	keyLearn:          SettingOff,
	keySearchDepth:    strconv.Itoa(DefaultSearchDepth),
}

// FilePath returns config file path.
func FilePath() (string, error) {
	return paths.ConfigFile()
}

func validateAgentsFileName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, `\`) {
		return "", fmt.Errorf("must be a file name, not a directory")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "~") {
		return "", fmt.Errorf("must be a relative path inside the project")
	}
	slashed := filepath.ToSlash(trimmed)
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(slashed)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("must stay inside the project directory")
	}
	return clean, nil
}

// Load reads persisted configuration.
func Load() map[string]string {
	cfg := make(map[string]string, len(defaults))
	for k, v := range defaults {
		cfg[k] = v
	}
	cfgPath, err := FilePath()
	if err != nil {
		return cfg
	}
	parsed, err := fsutil.ParseKeyValueFile(cfgPath)
	if err != nil {
		return cfg
	}
	for k, v := range parsed {
		if _, ok := defaults[k]; !ok {
			continue
		}
		switch k {
		case keySearchDepth:
			if n, convErr := strconv.Atoi(v); convErr == nil && n >= 1 {
				cfg[k] = strconv.Itoa(n)
			}
		case keyAgentsFile:
			if cleaned, valErr := validateAgentsFileName(v); valErr == nil {
				cfg[k] = cleaned
			}
		case keyEditor:
			if v == "" || isValidEditor(v) {
				cfg[k] = strings.ToLower(strings.TrimSpace(v))
			}
		case keyHUD:
			if v == SettingOn || v == SettingOff {
				cfg[k] = v
			}
		case keyHUDBrowser:
			if isValidHUDBrowser(v) {
				cfg[k] = strings.ToLower(v)
			}
		case keyHUDMonitor:
			if v == "-1" || v == "0" || v == "1" {
				cfg[k] = v
			}
		default:
			cfg[k] = v
		}
	}
	return cfg
}

// Save writes configuration to disk.
func Save(cfg map[string]string) error {
	cfgPath, err := FilePath()
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString("# reta settings — managed by 'reta config'\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, cfg[k])
	}
	return fsutil.WriteFileWithDir(cfgPath, []byte(b.String()), fsutil.DefaultFilePerm)
}

// SearchDepth returns configured search depth.
func SearchDepth() int {
	cfg := Load()
	if n, err := strconv.Atoi(cfg[keySearchDepth]); err == nil && n >= 1 {
		return n
	}
	return DefaultSearchDepth
}

// RuntimeSettings holds HUD and editor config.
type RuntimeSettings struct {
	Editor     string
	HUDEnabled bool
	HUDBrowser string
	HUDMonitor int
}

func editorFromConfig(cfg map[string]string) string {
	if val := cfg[keyEditor]; val != "" {
		return val
	}
	return DefaultEditor
}

func hudBrowserFromConfig(cfg map[string]string) string {
	val := strings.ToLower(strings.TrimSpace(cfg[keyHUDBrowser]))
	if isValidHUDBrowser(val) {
		return val
	}
	return DefaultHUDBrowser
}

func hudMonitorFromConfig(cfg map[string]string) int {
	switch cfg[keyHUDMonitor] {
	case "-1":
		return -1
	case "1":
		return 1
	default:
		return 0
	}
}

// LoadRuntime reads HUD and editor settings once.
func LoadRuntime() RuntimeSettings {
	cfg := Load()
	return RuntimeSettings{
		Editor:     editorFromConfig(cfg),
		HUDEnabled: cfg[keyHUD] != SettingOff,
		HUDBrowser: hudBrowserFromConfig(cfg),
		HUDMonitor: hudMonitorFromConfig(cfg),
	}
}

// LoadAgents reads agent file and template once.
func LoadAgents() (file, template string) {
	cfg := Load()
	return cfg[keyAgentsFile], cfg[keyAgentsTemplate]
}

// AgentsFile returns configured agent filename.
func AgentsFile() string {
	return Load()[keyAgentsFile]
}

// AgentsTemplate returns agent template path.
func AgentsTemplate() string {
	return Load()[keyAgentsTemplate]
}

// Editor returns configured code editor.
func Editor() string {
	return editorFromConfig(Load())
}

// HUDEnabled reports HUD enabled state.
func HUDEnabled() bool {
	return Load()[keyHUD] != SettingOff
}

func isValidHUDBrowser(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case HUDBrowserAuto, HUDBrowserDefault, HUDBrowserChrome, HUDBrowserFirefox, HUDBrowserSafari:
		return true
	default:
		return false
	}
}

func isValidEditor(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "code", "code-insiders", "cursor", "zed", "zeditor":
		return true
	default:
		return false
	}
}

func hasControlOrNewline(val string) bool {
	for _, r := range val {
		if r == '\r' || r == '\n' || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// HUDBrowser returns HUD browser choice.
func HUDBrowser() string {
	return hudBrowserFromConfig(Load())
}

// HUDMonitor returns HUD monitor offset.
func HUDMonitor() int {
	return hudMonitorFromConfig(Load())
}

func printHelp() {
	fmt.Println("Usage: reta config [--reset] [key] [value]")
	fmt.Println("")
	fmt.Println("View and change persistent reta settings.")
	fmt.Println("")
	fmt.Println("Keys:")
	fmt.Println("  agents-file      File created by 'reta init' (default: AGENTS.md; \"\" disables)")
	fmt.Println("  agents-template  Local prompt file copied into agents-file (default: empty)")
	fmt.Println("  editor           Editor for clickable links (code, cursor, zed; default: code)")
	fmt.Println("  hints            on/off (show or hide Next steps)")
	fmt.Println("  hud              on/off (floating clipboard patch popup; default: off)")
	fmt.Println("  hud-browser      auto/default/chrome/firefox/safari (default: auto)")
	fmt.Println("  hud-monitor      -1/0/1 (left, primary, or right monitor; default: 0)")
	fmt.Println("  learn            on/off (print underlying make commands)")
	fmt.Println("  search-depth     integer >= 1 (max depth for reta search)")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  --reset          Reset all settings to defaults")
	fmt.Println("  -h, --help       Show this help message")
}

func resetConfig(cfgPath string) error {
	if _, err := os.Stat(cfgPath); err == nil {
		if rmErr := os.Remove(cfgPath); rmErr != nil {
			return cli.Wrap(1, rmErr, "removing %s", cfgPath)
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("reset %s", cfgPath))
		return nil
	}
	ui.StatusOK(os.Stdout, "already at defaults")
	return nil
}

func printAllSettings(cfg map[string]string, cfgPath string) {
	palette := ui.Colors()
	fmt.Println("reta settings")
	fmt.Printf("  config: %s\n", cfgPath)
	fmt.Println("")
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		def := defaults[k]
		valStr := cfg[k]
		marker := ""
		if cfg[k] != def {
			marker = " (custom)"
		}
		extra := ""
		switch k {
		case keySearchDepth:
			extra = fmt.Sprintf("  %s(recommended: %s)%s", palette.Dim, def, palette.Reset)
		case keyAgentsFile:
			if valStr == "" {
				valStr = fmt.Sprintf("%s(disabled)%s", palette.Dim, palette.Reset)
			}
			extra = fmt.Sprintf("  %s(default: %s; \"\" disables)%s", palette.Dim, def, palette.Reset)
		case keyAgentsTemplate:
			if valStr == "" {
				valStr = fmt.Sprintf("%s(empty)%s", palette.Dim, palette.Reset)
			}
			extra = fmt.Sprintf("  %s(prompt file path; \"\" leaves blank)%s", palette.Dim, palette.Reset)
		case keyHUD:
			extra = fmt.Sprintf("  %s(floating clipboard patch popup)%s", palette.Dim, palette.Reset)
		case keyHUDBrowser:
			extra = fmt.Sprintf("  %s(auto, default, chrome, firefox, safari)%s", palette.Dim, palette.Reset)
		case keyHUDMonitor:
			extra = fmt.Sprintf("  %s(-1: left, 0: primary, 1: right)%s", palette.Dim, palette.Reset)
		}
		fmt.Printf("  %-17s %s%s%s\n", k, valStr, marker, extra)
	}
	fmt.Println("")
	fmt.Println("Change: reta config <key> <value>")
	fmt.Println("Clear:  reta config <key> \"\"")
}

func printSingleSetting(cfg map[string]string, key string) {
	palette := ui.Colors()
	switch key {
	case keySearchDepth:
		fmt.Printf("%s=%s  %s(recommended: %s)%s\n", key, cfg[key], palette.Dim, defaults[key], palette.Reset)
	case keyAgentsFile:
		if cfg[key] == "" {
			fmt.Printf("%s=  %s(disabled; skipped on reta init)%s\n", key, palette.Dim, palette.Reset)
		} else {
			fmt.Printf("%s=%s\n", key, cfg[key])
		}
	case keyAgentsTemplate:
		if cfg[key] == "" {
			fmt.Printf("%s=  %s(empty; creates blank file)%s\n", key, palette.Dim, palette.Reset)
		} else {
			fmt.Printf("%s=%s\n", key, cfg[key])
		}
	default:
		fmt.Printf("%s=%s\n", key, cfg[key])
	}
}

func validateSettingValue(key, rawVal string) (string, error) {
	if hasControlOrNewline(rawVal) {
		return "", cli.Exit(2, "invalid value for '%s' (control characters or newlines are not allowed).", key)
	}
	switch key {
	case keyHints, keyLearn, keyHUD:
		if rawVal != SettingOn && rawVal != SettingOff {
			return "", cli.Exit(2, "invalid value '%s' for '%s' (on/off).", rawVal, key)
		}
		return rawVal, nil
	case keyHUDBrowser:
		normalized := strings.ToLower(strings.TrimSpace(rawVal))
		if !isValidHUDBrowser(normalized) {
			return "", cli.Exit(2, "invalid value '%s' for 'hud-browser' (auto, default, chrome, firefox, safari).", normalized)
		}
		return normalized, nil
	case keyHUDMonitor:
		if rawVal != "-1" && rawVal != "0" && rawVal != "1" {
			return "", cli.Exit(2, "invalid value '%s' for 'hud-monitor' (-1, 0, or 1).", rawVal)
		}
		return rawVal, nil
	case keySearchDepth:
		n, err := strconv.Atoi(rawVal)
		if err != nil || n < 1 {
			return "", cli.Exit(2, "invalid value '%s' for 'search-depth' (integer >= 1).", rawVal)
		}
		return strconv.Itoa(n), nil
	case keyAgentsFile:
		cleaned, err := validateAgentsFileName(rawVal)
		if err != nil {
			return "", cli.Exit(2, "invalid value '%s' for 'agents-file' (%v).", rawVal, err)
		}
		return cleaned, nil
	case keyEditor:
		normalized := strings.ToLower(strings.TrimSpace(rawVal))
		if normalized == "" {
			return "", nil
		}
		if !isValidEditor(normalized) {
			return "", cli.Exit(2, "invalid value '%s' for 'editor' (code, code-insiders, cursor, zed, zeditor).", normalized)
		}
		return normalized, nil
	case keyAgentsTemplate:
		trimmed := strings.TrimSpace(rawVal)
		if trimmed == "" {
			return "", nil
		}
		expanded := paths.ExpandTilde(trimmed)
		abs, err := filepath.Abs(expanded)
		if err != nil {
			return "", cli.Exit(2, "invalid path '%s' for 'agents-template': %v", rawVal, err)
		}
		if info, statErr := os.Stat(abs); statErr == nil && info.IsDir() {
			return "", cli.Exit(2, "invalid value '%s' for 'agents-template' (path is a directory).", rawVal)
		}
		return abs, nil
	default:
		return rawVal, nil
	}
}

func printSettingUpdate(cfg map[string]string, key, val string) {
	palette := ui.Colors()
	switch key {
	case keySearchDepth:
		ui.StatusOK(os.Stdout, fmt.Sprintf("%s=%s  %s(recommended: %s)%s", key, val, palette.Dim, defaults[key], palette.Reset))
	case keyAgentsFile:
		if val == "" {
			ui.StatusOK(os.Stdout, fmt.Sprintf("%s=  %s(disabled)%s", key, palette.Dim, palette.Reset))
		} else {
			ui.StatusOK(os.Stdout, fmt.Sprintf("%s=%s", key, val))
		}
	case keyAgentsTemplate:
		if val == "" {
			ui.StatusOK(os.Stdout, fmt.Sprintf("%s=  %s(empty)%s", key, palette.Dim, palette.Reset))
		} else {
			ui.StatusOK(os.Stdout, fmt.Sprintf("%s=%s", key, val))
		}
	default:
		ui.StatusOK(os.Stdout, fmt.Sprintf("%s=%s", key, val))
	}

	switch {
	case key == keyHints && val == SettingOff:
		fmt.Println("Next steps hidden.")
	case key == keyHints && val == SettingOn:
		fmt.Println("Next steps shown.")
	case key == keyHUD && val == SettingOn:
		fmt.Println("HUD clipboard watcher enabled.")
	case key == keyHUD && val == SettingOff:
		fmt.Println("HUD clipboard watcher disabled.")
	case key == keyHUDMonitor:
		fmt.Printf("HUD monitor preference set to %s (falls back to 0 if unavailable).\n", val)
	case key == keyLearn && val == SettingOn:
		fmt.Println("Learning mode enabled.")
	case key == keyLearn && val == SettingOff:
		fmt.Println("Learning mode disabled.")
	case key == keyAgentsFile && val == "":
		fmt.Println("Agent file creation disabled for 'reta init'.")
	case key == keyAgentsFile:
		fmt.Printf("'reta init' will create %s.\n", val)
	case key == keyAgentsTemplate && val == "":
		fmt.Println("Agent template cleared; 'reta init' will create an empty file.")
	case key == keyAgentsTemplate:
		if _, err := os.Stat(val); err != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("File not found yet: %s ('reta init' will create an empty file until it exists).", val))
		} else if cfg[keyAgentsFile] == "" {
			fmt.Println("Note: 'agents-file' is currently disabled; set 'reta config agents-file AGENTS.md' to enable.")
		} else {
			fmt.Printf("'reta init' will copy this file into %s.\n", cfg[keyAgentsFile])
		}
	}
}

// Run executes config subcommand.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldReset bool
	var shouldShowHelp bool
	parser.Bool(&shouldReset, "reset", "")
	parser.Bool(&shouldShowHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if shouldShowHelp {
		printHelp()
		return nil
	}

	cfgPath, err := FilePath()
	if err != nil {
		return cli.Wrap(1, err, "resolving config path")
	}
	if shouldReset {
		return resetConfig(cfgPath)
	}

	cfg := Load()
	if len(pos) == 0 {
		printAllSettings(cfg, cfgPath)
		return nil
	}

	key := pos[0]
	if _, ok := defaults[key]; !ok {
		keys := make([]string, 0, len(defaults))
		for k := range defaults {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ui.PrintCommandError(os.Stderr, fmt.Sprintf("unknown setting '%s'.", key), "Valid: "+strings.Join(keys, ", "))
		return cli.Exit(1, "")
	}
	if len(pos) == 1 {
		printSingleSetting(cfg, key)
		return nil
	}
	if len(pos) > 2 {
		return cli.Exit(2, "unexpected argument: %s", pos[2])
	}

	val, valErr := validateSettingValue(key, pos[1])
	if valErr != nil {
		return valErr
	}
	cfg[key] = val
	if saveErr := Save(cfg); saveErr != nil {
		return cli.Wrap(1, saveErr, "saving config to %s", cfgPath)
	}
	printSettingUpdate(cfg, key, val)
	return nil
}
