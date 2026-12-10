package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestConfigLoadSaveAndReset(t *testing.T) {
	home := testutil.SetupEnv(t)

	cfg := Load()
	if cfg["hints"] != "on" || cfg["learn"] != "off" || cfg["search-depth"] != "4" || cfg["agents-file"] != "AGENTS.md" || cfg["agents-template"] != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	testutil.AssertExitCode(t, Run([]string{"--reset"}), 0)
	testutil.AssertExitCode(t, Run([]string{"--help"}), 0)

	testutil.AssertExitCode(t, Run([]string{"hints", "off"}), 0)
	testutil.AssertExitCode(t, Run([]string{"learn", "on"}), 0)
	testutil.AssertExitCode(t, Run([]string{"search-depth", "7"}), 0)

	if got := SearchDepth(); got != 7 {
		t.Fatalf("SearchDepth() = %d, want 7", got)
	}

	cfgPath := filepath.Join(home, ".config", "reta", "config")
	testutil.AssertFileExists(t, cfgPath)

	testutil.AssertExitCode(t, Run([]string{"--reset"}), 0)
	testutil.AssertFileNotExists(t, cfgPath)
	if got := SearchDepth(); got != DefaultSearchDepth {
		t.Fatalf("SearchDepth() after reset = %d, want %d", got, DefaultSearchDepth)
	}
}

func TestConfigLoadSanitization(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		key     string
		wantVal string
	}{
		{
			name:    "crlf_corrupt_lines_and_zero_depth",
			raw:     "# comment\r\ninvalid_line\r\nunknown=123\r\nsearch-depth=0\r\nhints=off\r\n",
			key:     "hints",
			wantVal: "off",
		},
		{
			name:    "invalid_search_depth_fallback",
			raw:     "search-depth=0\r\n",
			key:     "search-depth",
			wantVal: "4",
		},
		{
			name:    "unsafe_agents_file_fallback",
			raw:     "agents-file=../escape.md\n",
			key:     "agents-file",
			wantVal: DefaultAgentsFile,
		},
		{
			name:    "empty_agents_file_disables",
			raw:     "agents-file=\n",
			key:     "agents-file",
			wantVal: "",
		},
		{
			name:    "negative_search_depth_fallback",
			raw:     "search-depth=-5\n",
			key:     "search-depth",
			wantVal: "4",
		},
		{
			name:    "non_numeric_search_depth_fallback",
			raw:     "search-depth=abc\n",
			key:     "search-depth",
			wantVal: "4",
		},
		{
			name:    "invalid_hud_fallback",
			raw:     "hud=maybe\n",
			key:     "hud",
			wantVal: DefaultHUD,
		},
		{
			name:    "invalid_hud_monitor_fallback",
			raw:     "hud-monitor=2\n",
			key:     "hud-monitor",
			wantVal: DefaultHUDMonitor,
		},
		{
			name:    "invalid_hud_browser_fallback",
			raw:     "hud-browser=opera\n",
			key:     "hud-browser",
			wantVal: DefaultHUDBrowser,
		},
		{
			name:    "uppercase_hud_browser_normalized",
			raw:     "hud-browser=CHROME\n",
			key:     "hud-browser",
			wantVal: "chrome",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := testutil.SetTempHome(t)
			testutil.WriteFile(t, filepath.Join(home, ".config", "reta", "config"), tc.raw)
			if got := Load()[tc.key]; got != tc.wantVal {
				t.Fatalf("Load()[%q] = %q, want %q", tc.key, got, tc.wantVal)
			}
		})
	}
}

func TestConfigValidationErrors(t *testing.T) {
	home := testutil.SetupEnv(t)
	dirArg := t.TempDir()

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"unknown_key", []string{"unknown"}, 1},
		{"invalid_hints", []string{"hints", "maybe"}, 2},
		{"invalid_hud", []string{"hud", "maybe"}, 2},
		{"invalid_hud_browser", []string{"hud-browser", "opera"}, 2},
		{"hud_monitor_too_high", []string{"hud-monitor", "2"}, 2},
		{"hud_monitor_too_low", []string{"--", "hud-monitor", "-2"}, 2},
		{"hud_monitor_non_numeric", []string{"hud-monitor", "left"}, 2},
		{"zero_search_depth", []string{"search-depth", "0"}, 2},
		{"bad_flag", []string{"--bad-flag"}, 2},
		{"agents_file_parent_traversal", []string{"agents-file", "../escape.md"}, 2},
		{"agents_file_absolute", []string{"agents-file", filepath.Join(home, "abs.md")}, 2},
		{"agents_file_trailing_slash", []string{"agents-file", "docs/"}, 2},
		{"agents_file_trailing_backslash", []string{"agents-file", `docs\`}, 2},
		{"agents_file_dot", []string{"agents-file", "."}, 2},
		{"agents_file_dotdot", []string{"agents-file", ".."}, 2},
		{"agents_file_tilde", []string{"agents-file", "~/AGENTS.md"}, 2},
		{"agents_template_directory", []string{"agents-template", dirArg}, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}
}

func TestConfigAgentsFileTemplateAndListing(t *testing.T) {
	testutil.SetupEnv(t)

	if got := AgentsFile(); got != "AGENTS.md" {
		t.Fatalf("default AgentsFile() = %q, want AGENTS.md", got)
	}
	if got := AgentsTemplate(); got != "" {
		t.Fatalf("default AgentsTemplate() = %q, want empty", got)
	}
	if got := Editor(); got != DefaultEditor {
		t.Fatalf("default Editor() = %q, want %q", got, DefaultEditor)
	}
	testutil.AssertExitCode(t, Run([]string{"editor", "cursor"}), 0)
	if got := Editor(); got != "cursor" {
		t.Fatalf("Editor() after set = %q, want cursor", got)
	}
	testutil.AssertExitCode(t, Run([]string{"editor", ""}), 0)
	if got := Editor(); got != DefaultEditor {
		t.Fatalf("Editor() after clear = %q, want %q", got, DefaultEditor)
	}

	fileCases := []struct {
		in   string
		want string
	}{
		{"CLAUDE.md", "CLAUDE.md"},
		{"docs/AGENTS.md", "docs/AGENTS.md"},
		{"", ""},
	}
	for _, tc := range fileCases {
		testutil.AssertExitCode(t, Run([]string{"agents-file", tc.in}), 0)
		if got := AgentsFile(); got != tc.want {
			t.Fatalf("AgentsFile() after %q = %q, want %q", tc.in, got, tc.want)
		}
	}

	tplDir := t.TempDir()
	tplPath := testutil.WriteFile(t, filepath.Join(tplDir, "project.md"), "# Prompt\n")
	testutil.AssertExitCode(t, Run([]string{"agents-template", tplPath}), 0)
	if got := AgentsTemplate(); got != tplPath {
		t.Fatalf("AgentsTemplate() = %q, want %q", got, tplPath)
	}

	testutil.AssertExitCode(t, Run([]string{"agents-template", ""}), 0)
	if got := AgentsTemplate(); got != "" {
		t.Fatalf("expected cleared AgentsTemplate(), got %q", got)
	}

	missingTpl := filepath.Join(tplDir, "future.md")
	err, warnOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"agents-template", missingTpl}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, warnOut, "File not found yet")

	err, listOut := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	testutil.AssertExitCode(t, err, 0)
	for _, want := range []string{"reta settings", "agents-file", "agents-template", "hints", "learn", "search-depth"} {
		testutil.AssertContains(t, listOut, want)
	}

	err, hintsVal := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"hints"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, hintsVal, "hints=on")

	err, learnVal := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"learn"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, learnVal, "learn=off")

	testutil.AssertExitCode(t, Run([]string{"agents-file", ""}), 0)
	err, noteOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"agents-template", tplPath}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, noteOut, "currently disabled")
}

func TestConfigHUDAndMonitorSettings(t *testing.T) {
	testutil.SetupEnv(t)

	if HUDEnabled() {
		t.Fatal("expected default HUDEnabled() == false")
	}
	if got := HUDMonitor(); got != 0 {
		t.Fatalf("expected default HUDMonitor() == 0, got %d", got)
	}

	testutil.AssertExitCode(t, Run([]string{"hud", "on"}), 0)
	if !HUDEnabled() {
		t.Fatal("expected HUDEnabled() == true after setting on")
	}
	testutil.AssertExitCode(t, Run([]string{"hud", "off"}), 0)
	if HUDEnabled() {
		t.Fatal("expected HUDEnabled() == false after setting off")
	}

	for _, tc := range []struct {
		in   string
		want int
	}{
		{"-1", -1},
		{"0", 0},
		{"1", 1},
	} {
		testutil.AssertExitCode(t, Run([]string{"--", "hud-monitor", tc.in}), 0)
		if got := HUDMonitor(); got != tc.want {
			t.Fatalf("HUDMonitor() after %q = %d, want %d", tc.in, got, tc.want)
		}
	}

	if got := HUDBrowser(); got != DefaultHUDBrowser {
		t.Fatalf("default HUDBrowser() = %q, want %q", got, DefaultHUDBrowser)
	}
	for _, browser := range []string{"default", "CHROME", "firefox", "safari", "auto"} {
		testutil.AssertExitCode(t, Run([]string{"hud-browser", browser}), 0)
		if got := HUDBrowser(); got != strings.ToLower(browser) {
			t.Fatalf("HUDBrowser() after %q = %q", browser, got)
		}
	}

	testutil.AssertExitCode(t, Run([]string{"agents-file", ""}), 0)
	err, afOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"agents-file"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, afOut, "disabled")

	err, atOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"agents-template"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, atOut, "empty")

	home := testutil.SetTempHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".config", "reta", "config"), "editor=vim\n")
	if got := Editor(); got != DefaultEditor {
		t.Fatalf("invalid persisted editor must fall back to %q, got %q", DefaultEditor, got)
	}

	extraErrCases := []struct {
		name string
		args []string
		code int
	}{
		{"invalid_editor", []string{"editor", "vim"}, 2},
		{"extra_arg", []string{"hints", "on", "extra"}, 2},
		{"newline_in_value", []string{"agents-file", "AGENTS.md\nbad"}, 2},
		{"control_char_in_value", []string{"agents-file", "AGENTS.md\x00bad"}, 2},
	}
	for _, tc := range extraErrCases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}
}
