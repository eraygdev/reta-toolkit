package adopt

import (
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestGenerateBaseMatrixDocumentsTargets(t *testing.T) {
	doc := GenerateBaseMatrix(reta.BaseMK)
	testutil.AssertContains(t, doc, "# Inherited base targets (from ~/.reta/lib/base.mk):")

	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?m)^#\s+up\s+Start the stack\s+-> docker compose up -d$`),
		regexp.MustCompile(`(?m)^#\s+down\s+Stop the stack\s+-> docker compose down$`),
		regexp.MustCompile(`(?m)^#\s+logs\s+Stream logs \(this terminal\)\s+-> docker compose logs -f --tail 50$`),
		regexp.MustCompile(`(?m)^#\s+clean\s+Remove Python caches\s+-> delete __pycache__, \*\.pyc, \.pytest_cache, coverage$`),
		regexp.MustCompile(`(?m)^#\s+export\s+Export source for AI context \(DIR=\$\(DIR\)\)\s+-> reta export --dir \$\(DIR\)$`),
		regexp.MustCompile(`(?m)^#\s+clean-export\s+Remove old export and regenerate \(DIR=\$\(DIR\)\)\s+-> reta export --dir \$\(DIR\) --clean$`),
		regexp.MustCompile(`(?m)^#\s+clean-exports\s+Delete all files inside exports/ \(with confirmation\)\s+-> reta export --dir \$\(DIR\) --clean-exports$`),
		regexp.MustCompile(`(?m)^#\s+check-secrets\s+Scan repo for tracked .env files and leaked secrets\s+-> reta check-secrets$`),
		regexp.MustCompile(`(?m)^#\s+check\s+Run linters \(ruff, mypy\) and test suite\s+-> check\.sh \(ruff, mypy, \$\(TEST_CMD\)\)$`),
		regexp.MustCompile(`(?m)^#\s+test\s+Run test suite \(uses TEST_CMD\)\s+-> check\.sh --test-only \(\$\(TEST_CMD\)\)$`),
	}
	for _, p := range patterns {
		if !p.MatchString(doc) {
			t.Fatalf("GenerateBaseMatrix output missing pattern %s:\n%s", p, doc)
		}
	}
}

func TestAlreadyUsesReta(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  bool
	}{
		{"active_reta_base", "include $(RETA_BASE)\n", true},
		{"active_base_mk_path", "include ~/.reta/lib/base.mk\n", true},
		{"commented_include", "# include $(RETA_BASE)\nall:\n\techo hi\n", false},
		{"plain_makefile", "APP := demo\nall:\n\techo hi\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := AlreadyUsesReta(tc.input); got != tc.want {
				t.Fatalf("AlreadyUsesReta() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLoadBaseTargets(t *testing.T) {
	targets := LoadBaseTargets(reta.BaseMK)
	for _, expected := range []string{"help", "up", "down", "logs", "clean", "clean-docker", "export", "git-sync", "check-secrets"} {
		if !targets[expected] {
			t.Fatalf("expected base target %q to be loaded", expected)
		}
	}
	if targets["check"] || targets["test"] {
		t.Fatal("quality targets 'check' and 'test' must not be loaded as colliding base targets")
	}
	if targets[".PHONY"] || targets[".DEFAULT_GOAL"] {
		t.Fatal("directives must not be loaded as base targets")
	}
}

func TestSplitBlocks(t *testing.T) {
	cases := []struct {
		name      string
		lines     []string
		wantKind  string
		wantLen   int
		wantCount int
		checkLine string
	}{
		{
			name:      "multiline_assignment_and_target",
			lines:     []string{`SRCS := a.py \`, `        b.py \`, "        c.py", "build:", "\tpython $(SRCS)"},
			wantKind:  "directive",
			wantLen:   3,
			checkLine: "\tpython $(SRCS)",
		},
		{
			name:     "nested_conditionals",
			lines:    []string{"ifeq ($(ENV),prod)", "ifdef DEBUG", "FLAGS := -g", "endif", "else", "FLAGS := -O2", "endif", "run:", "\techo $(FLAGS)"},
			wantKind: "directive",
			wantLen:  7,
		},
		{
			name:     "define_block",
			lines:    []string{"define HELPER_MSG", "usage: make run", "endef", "run:", "\techo ok"},
			wantKind: "directive",
			wantLen:  3,
		},
		{
			name:      "blank_lines_inside_recipe",
			lines:     []string{"deploy:", "\techo step1", "", "\techo step2", "", "test:", "\tpytest"},
			wantKind:  "target",
			wantLen:   4,
			wantCount: 2,
			checkLine: "\techo step2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blocks := splitBlocks(tc.lines)
			if tc.wantCount > 0 {
				var targetCount int
				var firstTarget block
				for _, b := range blocks {
					if b.Kind == "target" {
						if targetCount == 0 {
							firstTarget = b
						}
						targetCount++
					}
				}
				if targetCount != tc.wantCount || len(firstTarget.Lines) != tc.wantLen || firstTarget.Lines[3] != tc.checkLine {
					t.Fatalf("unexpected recipe block split: count=%d first=%+v", targetCount, firstTarget)
				}
				return
			}
			if blocks[0].Kind != tc.wantKind || len(blocks[0].Lines) != tc.wantLen {
				t.Fatalf("unexpected block[0]: %+v", blocks[0])
			}
			if tc.checkLine != "" && blocks[1].Lines[1] != tc.checkLine {
				t.Fatalf("unexpected block[1]: %+v", blocks[1])
			}
		})
	}
}

func TestExtractHelpDescriptions(t *testing.T) {
	blocks := splitBlocks([]string{
		"help:",
		`	@echo "  make status   Show service status"`,
		`	@echo "  make lint - Run ruff checks"`,
		`	@echo "  make fmt : Format source files"`,
		`	@printf "  %-10s %s\n" "build" "Build binary"`,
		`	@echo "Example: make train EPOCHS=30"`,
		`	@echo "  n8n-publish       Publish all workflows"`,
		`	@echo "  cd ~/projects/demo"`,
		"n8n-publish:",
		"\techo ok",
	})
	descs := extractHelpDescriptions(blocks)
	want := map[string]string{
		"status":      "Show service status",
		"lint":        "Run ruff checks",
		"fmt":         "Format source files",
		"build":       "Build binary",
		"n8n-publish": "Publish all workflows",
	}
	if !reflect.DeepEqual(descs, want) {
		t.Fatalf("got %v, want %v", descs, want)
	}
}

func TestClassifyHeading(t *testing.T) {
	lines := []string{
		"# === DATA MODEL ===",
		"a:",
		"",
		"# --- DOCKER ---",
		"b:",
		"",
		"# ═══════════════════════════════════════════════════════════",
		"# N8N WORKFLOWS — Export / Import (exports/ folder)",
		"# ═══════════════════════════════════════════════════════════",
		"export-workflows:",
		"\techo ok",
		"",
		"# --- Broken Header",
		"",
		"# Database Tasks",
		"migrate:",
		"\techo ok",
		"",
		"# This is a normal explanatory sentence.",
		"seed:",
		"\techo ok",
		"",
		"# TRAILING HEADING",
	}
	blocks := splitBlocks(lines)
	got := make(map[string][2]string)
	for i, b := range blocks {
		if b.Kind == "comment" {
			st, title := classifyHeading(blocks, i)
			got[b.Lines[0]] = [2]string{st, title}
		}
	}

	expected := []struct {
		line string
		want [2]string
	}{
		{"# === DATA MODEL ===", [2]string{"heading", "DATA MODEL"}},
		{"# --- DOCKER ---", [2]string{"heading", "DOCKER"}},
		{"# N8N WORKFLOWS — Export / Import (exports/ folder)", [2]string{"heading", "N8N WORKFLOWS — Export / Import (exports/ folder)"}},
		{"# --- Broken Header", [2]string{"uncertain", "Broken Header"}},
		{"# Database Tasks", [2]string{"uncertain", "Database Tasks"}},
		{"# This is a normal explanatory sentence.", [2]string{"normal", ""}},
		{"# TRAILING HEADING", [2]string{"uncertain", "TRAILING HEADING"}},
	}
	for _, tc := range expected {
		if got[tc.line] != tc.want {
			t.Fatalf("classifyHeading(%q) = %v, want %v", tc.line, got[tc.line], tc.want)
		}
	}
}

func TestConvertMakefileEndToEnd(t *testing.T) {
	baseTargets := LoadBaseTargets(reta.BaseMK)
	header := LoadTemplateHeader(false, false)

	raw := strings.Join([]string{
		"# === Project Header ===",
		".DEFAULT_GOAL := help",
		"SHELL := /bin/bash",
		"SHELL_CUSTOM := /bin/zsh",
		"APP := demo",
		"",
		"# ====================",
		"# HELP",
		"# ====================",
		"help:",
		`	@echo "  make status   Check status"`,
		`	@printf "  %-10s %s\n" "build" "Build binary"`,
		"",
		"status:",
		"\t@echo $(APP)",
		"",
		"prep:",
		"\t@echo prep",
		"",
		"# --- DATA ---",
		"migrate: # Run DB migrations",
		"\talembic upgrade head",
		"",
		"## DOCKER",
		"up:",
		"\tdocker compose up -d",
		"",
		"clean:",
		"\trm -rf dist",
		"",
		"# --- Half Heading",
		"",
		"# Database Tasks",
		"build:",
		"\tgo build ./...",
		"",
		"# TRAILING SECTION",
	}, "\n")

	converted, report := ConvertMakefile(raw, baseTargets, header)

	if !AlreadyUsesReta(converted) {
		t.Fatal("converted Makefile must be recognized as using base.mk")
	}
	for _, want := range []string{
		"# Project Header\n",
		"# .DEFAULT_GOAL := help",
		"# SHELL := /bin/bash",
		"SHELL_CUSTOM := /bin/zsh",
		"# HELP\n",
		"# DOCKER\n",
		"# === DATA ===",
		"status:  ## Check status",
		"prep:  ## EDIT_HERE: add description",
		"migrate:  ## Run DB migrations",
		"build:  ## Build binary",
		"\talembic upgrade head",
		"# EDIT_HERE: verify if 'Half Heading'",
		"# EDIT_HERE: verify if 'Database Tasks'",
		"# EDIT_HERE: verify if 'TRAILING SECTION'",
	} {
		testutil.AssertContains(t, converted, want)
	}
	testutil.AssertNotContains(t, converted, "# === HELP ===")
	testutil.AssertNotContains(t, converted, "# === DOCKER ===")
	if len(report.CommentedTargets) != 3 {
		t.Fatalf("expected 3 commented targets, got %v", report.CommentedTargets)
	}
}

func TestLoadTemplateHeaderManagedBoundaries(t *testing.T) {
	cases := []struct {
		name        string
		forAdopt    bool
		wantPrefix  string
		wantSuffix  string
		wantStrings []string
		banStrings  []string
	}{
		{
			name:        "adopt_header_omits_boilerplate",
			forAdopt:    true,
			wantPrefix:  ManagedStartMarker + "\n",
			wantSuffix:  ManagedEndMarker + "\n",
			wantStrings: []string{"include $(RETA_BASE)"},
			banStrings:  []string{"TEST_CMD ?=", "# Project Targets"},
		},
		{
			name:        "init_header_includes_boilerplate",
			forAdopt:    false,
			wantStrings: []string{ManagedStartMarker, ManagedEndMarker, "# Project Targets", "TEST_CMD ?="},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := LoadTemplateHeader(tc.forAdopt, false)
			if tc.wantPrefix != "" && !strings.HasPrefix(got, tc.wantPrefix) {
				t.Fatalf("missing prefix %q:\n%s", tc.wantPrefix, got)
			}
			if tc.wantSuffix != "" && !strings.HasSuffix(got, tc.wantSuffix) {
				t.Fatalf("missing suffix %q:\n%s", tc.wantSuffix, got)
			}
			for _, w := range tc.wantStrings {
				testutil.AssertContains(t, got, w)
			}
			for _, b := range tc.banStrings {
				testutil.AssertNotContains(t, got, b)
			}
		})
	}
}

func TestUpgradeManagedBlockMarkersAndLegacy(t *testing.T) {
	newBlock := LoadManagedBlock()

	cases := []struct {
		name        string
		input       string
		wantErr     bool
		wantWarns   []string
		wantStrings []string
		banStrings  []string
	}{
		{
			name: "markers_with_custom_line_and_preserved_check",
			input: strings.Join([]string{
				ManagedStartMarker, "# old header", "RETA_BASE := $(HOME)/.reta/lib/base.mk",
				"include $(RETA_BASE)", "CUSTOM_INSIDE := bad", ManagedEndMarker, "",
				"check:  ## Run linters", "\t@$(HOME)/.reta/lib/check.sh", "",
				"deploy:  ## Deploy app", "\t@echo deploy",
			}, "\n"),
			wantWarns:   []string{"CUSTOM_INSIDE"},
			wantStrings: []string{"check:  ## Run linters", "\t@$(HOME)/.reta/lib/check.sh", "deploy:  ## Deploy app", "DO NOT EDIT THIS BLOCK"},
			banStrings:  []string{"# old header", "CUSTOM_INSIDE", "# [reta] Commented out 'check'"},
		},
		{
			name: "legacy_without_markers",
			input: strings.Join([]string{
				"# Project Makefile (powered by ~/.reta/lib/base.mk)",
				"RETA_BASE := $(HOME)/.reta/lib/base.mk", "ifeq ($(wildcard $(RETA_BASE)),)",
				"$(error $(RETA_BASE) missing)", "endif", "include $(RETA_BASE)", "",
				"# Inherited base targets (from ~/.reta/lib/base.mk):", "#   help  Show all targets", "",
				"TEST_CMD ?= pytest -q", "", "# === Quality & Tests ===",
				"check:  ## Run linters", "\t@$(HOME)/.reta/lib/check.sh", "",
				"custom:  ## Keep me", "\t@echo keep",
			}, "\n"),
			wantStrings: []string{ManagedStartMarker, ManagedEndMarker, "TEST_CMD ?= pytest -q", "check:  ## Run linters", "\t@$(HOME)/.reta/lib/check.sh", "custom:  ## Keep me"},
			banStrings:  []string{"# [reta] Commented out 'check'"},
		},
		{
			name:        "legacy_test_target_preserved",
			input:       "include $(RETA_BASE)\n# === Quality & Tests ===\ntest:  ## Run tests\n\t@$(HOME)/.reta/lib/check.sh --test-only\n",
			wantStrings: []string{"test:  ## Run tests", "\t@$(HOME)/.reta/lib/check.sh --test-only"},
			banStrings:  []string{"# [reta] Commented out 'test'"},
		},
		{
			name:    "missing_end_marker",
			input:   ManagedStartMarker + "\ninclude $(RETA_BASE)\n",
			wantErr: true,
		},
		{
			name:    "orphan_end_marker",
			input:   "include $(RETA_BASE)\n" + ManagedEndMarker + "\n",
			wantErr: true,
		},
		{
			name:    "non_reta_makefile",
			input:   "all:\n\techo hi\n",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			updated, warnings, err := UpgradeManagedBlock(tc.input, newBlock)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(warnings) != len(tc.wantWarns) {
				t.Fatalf("warnings = %v, want %v", warnings, tc.wantWarns)
			}
			for i, w := range tc.wantWarns {
				testutil.AssertContains(t, warnings[i], w)
			}
			for _, w := range tc.wantStrings {
				testutil.AssertContains(t, updated, w)
			}
			for _, b := range tc.banStrings {
				testutil.AssertNotContains(t, updated, b)
			}
		})
	}
}

func TestAdoptPreservesCheckAndTestTargets(t *testing.T) {
	baseTargets := LoadBaseTargets(reta.BaseMK)
	header := LoadTemplateHeader(true, false)

	raw := strings.Join([]string{
		"check:  ## Custom check target",
		"\tgo vet ./...",
		"",
		"test:  ## Custom test target",
		"\tgo test ./...",
	}, "\n") + "\n"

	converted, report := ConvertMakefile(raw, baseTargets, header)
	testutil.AssertContains(t, converted, "check:  ## Custom check target")
	testutil.AssertContains(t, converted, "\tgo vet ./...")
	testutil.AssertContains(t, converted, "test:  ## Custom test target")
	testutil.AssertContains(t, converted, "\tgo test ./...")
	testutil.AssertNotContains(t, converted, "# [reta] Commented out 'check'")
	testutil.AssertNotContains(t, converted, "# [reta] Commented out 'test'")

	for _, c := range report.CommentedTargets {
		if c == "check" || c == "test" {
			t.Fatalf("target %q must not be commented out in report", c)
		}
	}
}

func TestSkipsGreetingHIWhenOriginalDefinesHI(t *testing.T) {
	baseTargets := LoadBaseTargets(reta.BaseMK)
	headerWithHI := LoadTemplateHeader(true, true)
	raw := "hi:  ## Custom hi target\n\t@echo custom\n"

	converted, _ := ConvertMakefile(raw, baseTargets, headerWithHI)
	if strings.Count(converted, "\nhi:") != 1 {
		t.Fatalf("expected exactly 1 hi target, got:\n%s", converted)
	}
	testutil.AssertContains(t, converted, "Custom hi target")
	testutil.AssertNotContains(t, converted, "Say hello")
}

func TestConvertMakefileAdjacentCommentAndBlankCollapse(t *testing.T) {
	baseTargets := LoadBaseTargets(reta.BaseMK)
	header := LoadTemplateHeader(true, false)

	raw := strings.Join([]string{
		"# Usage: make run",
		"# Run local development server",
		"run:",
		"\t@echo running",
		"", "", "", "",
		"existing:  ## Already documented",
		"\t@echo ok",
	}, "\n")

	converted, report := ConvertMakefile(raw, baseTargets, header)
	testutil.AssertContains(t, converted, "run:  ## Run local development server")
	testutil.AssertContains(t, converted, "existing:  ## Already documented")
	testutil.AssertNotContains(t, converted, "\n\n\n\n")
	if len(report.AnnotatedTargets) != 1 || report.AnnotatedTargets[0] != "run" {
		t.Fatalf("unexpected AnnotatedTargets: %v", report.AnnotatedTargets)
	}
}

func TestAdoptFileAndRunCLI(t *testing.T) {
	testutil.SetupEnv(t)

	cliCases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"bad_flag", []string{"--bad-flag"}, 2},
		{"extra_positional", []string{"one", "two"}, 2},
		{"missing_file", []string{filepath.Join(t.TempDir(), "missing.mk")}, 1},
	}
	for _, tc := range cliCases {
		t.Run("CLI/"+tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	dir := t.TempDir()
	mkPath := filepath.Join(dir, "Makefile")
	orig := "serve:\n\t@echo serve\n"
	testutil.WriteFile(t, mkPath, orig)

	changed, _, err := AdoptFile(mkPath, Options{DryRun: true, NoHints: true})
	if err != nil || !changed {
		t.Fatalf("AdoptFile(DryRun) = (%v, %v), want (true, nil)", changed, err)
	}
	testutil.AssertFileNotExists(t, mkPath+".bak")
	if retasign.ReadSignatureID(dir) != "" {
		t.Fatal("DryRun must not create .retasign")
	}
	if testutil.ReadFile(t, mkPath) != orig {
		t.Fatal("DryRun must not modify Makefile")
	}

	testutil.AssertExitCode(t, Run([]string{mkPath, "--no-hints"}), 0)
	testutil.AssertFileExists(t, mkPath+".bak")
	if retasign.ReadSignatureID(dir) == "" {
		t.Fatal("expected adopt-makefile to create .retasign")
	}
	if !AlreadyUsesReta(testutil.ReadFile(t, mkPath)) {
		t.Fatalf("expected converted Makefile to use base.mk:\n%s", testutil.ReadFile(t, mkPath))
	}

	changedAgain, _, err := AdoptFile(mkPath, Options{NoHints: true})
	if err != nil || changedAgain {
		t.Fatalf("second AdoptFile should skip already converted file, got (%v, %v)", changedAgain, err)
	}
}

func TestAdoptEdgeCasesAndMatrix(t *testing.T) {
	testutil.SetupEnv(t)

	for _, in := range []string{"", "# comment only\n"} {
		if got := GenerateBaseMatrix(in); got != "" {
			t.Fatalf("GenerateBaseMatrix(%q) = %q, want empty", in, got)
		}
	}

	withHI := LoadTemplateHeader(true, true)
	testutil.AssertContains(t, withHI, "hi:  ## Say hello")

	updated, warnings, err := UpgradeManagedBlock("include ~/.reta/lib/base.mk\ncustom:\n\t@echo ok\n", LoadManagedBlock())
	if err != nil || len(warnings) != 0 {
		t.Fatalf("UpgradeManagedBlock legacy failed: warnings=%v err=%v", warnings, err)
	}
	testutil.AssertContains(t, updated, ManagedStartMarker)
	testutil.AssertContains(t, updated, "custom:\n\t@echo ok")

	dir := t.TempDir()
	mkPath := testutil.WriteFile(t, filepath.Join(dir, "Makefile"), strings.Join([]string{
		"t1:\n\t@echo 1",
		"t2:\n\t@echo 2",
		"t3:\n\t@echo 3",
		"t4:\n\t@echo 4",
		"t5:\n\t@echo 5",
		"t6:\n\t@echo 6",
		"t7:\n\t@echo 7",
	}, "\n")+"\n")

	var changed bool
	var rep Report
	var adoptErr error
	out := testutil.CaptureStdout(t, func() {
		changed, rep, adoptErr = AdoptFile(mkPath, Options{NoBackup: true, NoHints: true})
	})
	if adoptErr != nil || !changed || len(rep.HiddenTargets) != 7 {
		t.Fatalf("AdoptFile(NoBackup) = (changed=%v, hidden=%d, err=%v)", changed, len(rep.HiddenTargets), adoptErr)
	}
	testutil.AssertFileNotExists(t, mkPath+".bak")
	testutil.AssertContains(t, out, "(+2 more)")
}

func TestConvertMakefileAdditionalConstructsAndMissingFile(t *testing.T) {
	baseTargets := LoadBaseTargets(reta.BaseMK)
	header := LoadTemplateHeader(true, false)

	raw := strings.Join([]string{
		"ifeq ($(ENV),prod)",
		"ifdef TRACE",
		"FLAGS := -v",
		"endif",
		"endif",
		"",
		"define BANNER",
		"hello world",
		"endef",
		"",
		"foo bar:",
		"\t@echo multi",
		"",
		"deploy: foo bar",
		"\t@echo deploy",
		"",
		"empty_hash: #",
		"\t@echo empty",
	}, "\n") + "\n"

	converted, _ := ConvertMakefile(raw, baseTargets, header)
	for _, want := range []string{
		"ifeq ($(ENV),prod)\nifdef TRACE\nFLAGS := -v\nendif\nendif",
		"define BANNER\nhello world\nendef",
		"foo bar:  ## EDIT_HERE: add description",
		"deploy: foo bar  ## EDIT_HERE: add description",
		"empty_hash: #",
	} {
		testutil.AssertContains(t, converted, want)
	}

	if _, _, err := AdoptFile(filepath.Join(t.TempDir(), "missing.mk"), Options{NoHints: true}); err == nil {
		t.Fatal("expected AdoptFile on missing file to return error")
	}
}

func TestDemoteEmptySectionsPreMarkerContentAndSummaryOnly(t *testing.T) {
	testutil.SetupEnv(t)
	baseTargets := LoadBaseTargets(reta.BaseMK)
	header := LoadTemplateHeader(true, false)

	raw := strings.Join([]string{
		"# === CONFIG ===",
		"ENV ?= dev",
		".PHONY: build",
		"",
		"# === BUILD ===",
		"build:",
		"\t@echo building",
	}, "\n") + "\n"

	converted, report := ConvertMakefile(raw, baseTargets, header)
	testutil.AssertNotContains(t, converted, "# === CONFIG ===")
	testutil.AssertContains(t, converted, "# CONFIG\n")
	testutil.AssertContains(t, converted, "# === BUILD ===")
	if len(report.Headings) != 1 || report.Headings[0] != "BUILD" {
		t.Fatalf("Headings = %v, want [BUILD]", report.Headings)
	}

	withPreamble := strings.Join([]string{
		"# Keep top preamble",
		ManagedStartMarker,
		"# old",
		"include $(RETA_BASE)",
		ManagedEndMarker,
		"run:  ## Run",
		"\t@echo run",
	}, "\n") + "\n"
	upgraded, _, err := UpgradeManagedBlock(withPreamble, LoadManagedBlock())
	if err != nil {
		t.Fatalf("UpgradeManagedBlock failed: %v", err)
	}
	if !strings.HasPrefix(upgraded, "# Keep top preamble\n"+ManagedStartMarker) {
		t.Fatalf("expected preamble preserved before managed block:\n%s", upgraded)
	}

	dir := t.TempDir()
	mkPath := testutil.WriteFile(t, filepath.Join(dir, "Makefile"), "serve:\n\t@echo ok\n")
	err, out := testutil.CaptureStdoutErr(t, func() error {
		return Run([]string{mkPath, "--summary-only", "--no-hints"})
	})
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertNotContains(t, out, "converted Makefile")
	testutil.AssertContains(t, out, "Needs description:")
}
