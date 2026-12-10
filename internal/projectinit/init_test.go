package projectinit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/adopt"
	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestInitScaffoldsAndConverts(t *testing.T) {
	testutil.SetupEnv(t)

	proj := filepath.Join(t.TempDir(), "fresh")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{proj}), 0)

	for _, f := range []string{"Makefile", ".env.example", ".exportignore", ".gitignore", "README.md", ".retasign", "AGENTS.md"} {
		testutil.AssertFileExists(t, filepath.Join(proj, f))
	}
	testutil.AssertContains(t, testutil.ReadFile(t, filepath.Join(proj, ".exportignore")), "# INCLUDE")
	if agentsRaw := testutil.ReadFile(t, filepath.Join(proj, "AGENTS.md")); len(agentsRaw) != 0 {
		t.Fatalf("expected empty default AGENTS.md, got len=%d", len(agentsRaw))
	}
	if ver := retasign.ReadTemplateVersion(proj); ver != retasign.CurrentTemplateVersion() {
		t.Fatalf("scaffolded .retasign template version = %q, want %q", ver, retasign.CurrentTemplateVersion())
	}

	updErr, updOut := testutil.CaptureStdoutErr(t, func() error {
		return Run([]string{proj, "--update"})
	})
	testutil.AssertExitCode(t, updErr, 0)
	testutil.AssertContains(t, updOut, "Makefile (already up to date)")
	testutil.AssertNotContains(t, updOut, "WARN")

	existing := filepath.Join(t.TempDir(), "existing")
	mkPath := testutil.WriteFile(t, filepath.Join(existing, "Makefile"), "custom:\n\techo hi\n")
	testutil.AssertExitCode(t, Run([]string{existing}), 0)
	if got := testutil.ReadFile(t, mkPath); got != "custom:\n\techo hi\n" {
		t.Fatalf("expected Makefile untouched without --convert, got:\n%s", got)
	}

	testutil.AssertExitCode(t, Run([]string{existing, "--convert"}), 0)
	testutil.AssertFileExists(t, filepath.Join(existing, "Makefile.bak"))
	conv := testutil.ReadFile(t, mkPath)
	testutil.AssertContains(t, conv, "include $(RETA_BASE)")
	testutil.AssertContains(t, conv, adopt.ManagedStartMarker)
}

func TestInitUpdateManagedBlockAndBackupFlags(t *testing.T) {
	testutil.SetupEnv(t)

	proj := filepath.Join(t.TempDir(), "proj")
	oldMakefile := strings.Join([]string{
		adopt.ManagedStartMarker,
		"# old managed header",
		"RETA_BASE := $(HOME)/.reta/lib/base.mk",
		"include $(RETA_BASE)",
		adopt.ManagedEndMarker,
		"",
		"serve:  ## Run custom server",
		"\t@echo serving",
	}, "\n") + "\n"
	mkPath := testutil.WriteFile(t, filepath.Join(proj, "Makefile"), oldMakefile)
	testutil.WriteFile(t, filepath.Join(proj, retasign.SignFilename), "RETA*rid555666777888r\ntemplate=0.1.0\n")

	testutil.AssertExitCode(t, Run([]string{proj, "--update", "--dry-run"}), 0)
	testutil.AssertFileNotExists(t, mkPath+".bak")
	if ver := retasign.ReadTemplateVersion(proj); ver != "0.1.0" {
		t.Fatalf("--dry-run must not modify .retasign, got %q", ver)
	}

	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	testutil.AssertFileExists(t, mkPath+".bak")
	updated := testutil.ReadFile(t, mkPath)
	testutil.AssertNotContains(t, updated, "# old managed header")
	testutil.AssertContains(t, updated, "serve:  ## Run custom server")
	testutil.AssertContains(t, updated, "DO NOT EDIT THIS BLOCK")
	if gotID := retasign.ReadSignatureID(proj); gotID != "rid555666777888r" {
		t.Fatalf("expected existing project ID preserved, got %q", gotID)
	}
	if gotVer := retasign.ReadTemplateVersion(proj); gotVer != retasign.CurrentTemplateVersion() {
		t.Fatalf("expected updated .retasign version %q, got %q", retasign.CurrentTemplateVersion(), gotVer)
	}

	_ = os.Remove(mkPath + ".bak")
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	testutil.AssertFileNotExists(t, mkPath+".bak")

	testutil.WriteFile(t, mkPath, oldMakefile)
	testutil.AssertExitCode(t, Run([]string{proj, "--update", "--no-backup"}), 0)
	testutil.AssertFileNotExists(t, mkPath+".bak")

	testutil.AssertExitCode(t, Run([]string{proj, "--convert", "--update"}), 2)
}

func TestInitUpdateSkipsNonRetaMakefile(t *testing.T) {
	testutil.SetupEnv(t)

	proj := t.TempDir()
	mkPath := testutil.WriteFile(t, filepath.Join(proj, "Makefile"), "plain:\n\techo plain\n")
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	if got := testutil.ReadFile(t, mkPath); got != "plain:\n\techo plain\n" {
		t.Fatalf("non-reta Makefile must remain untouched, got:\n%s", got)
	}
}

func TestInitAgentsFileRenameDisableAndTemplate(t *testing.T) {
	testutil.SetupEnv(t)

	wantBody := "# Agent Rules\nFollow project conventions.\n"
	promptPath := testutil.WriteFile(t, filepath.Join(t.TempDir(), "project.md"), wantBody)

	testutil.AssertExitCode(t, config.Run([]string{"agents-file", "CLAUDE.md"}), 0)
	testutil.AssertExitCode(t, config.Run([]string{"agents-template", promptPath}), 0)

	projCustom := filepath.Join(t.TempDir(), "custom")
	if err := os.MkdirAll(projCustom, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{projCustom}), 0)
	if got := testutil.ReadFile(t, filepath.Join(projCustom, "CLAUDE.md")); got != wantBody {
		t.Fatalf("CLAUDE.md = %q, want %q", got, wantBody)
	}
	testutil.AssertFileNotExists(t, filepath.Join(projCustom, "AGENTS.md"))

	testutil.AssertExitCode(t, config.Run([]string{"agents-template", ""}), 0)
	projBlank := filepath.Join(t.TempDir(), "blank")
	if err := os.MkdirAll(projBlank, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{projBlank}), 0)
	if blankBody := testutil.ReadFile(t, filepath.Join(projBlank, "CLAUDE.md")); len(blankBody) != 0 {
		t.Fatalf("expected empty CLAUDE.md after clearing template, got len=%d", len(blankBody))
	}

	testutil.AssertExitCode(t, config.Run([]string{"agents-file", ""}), 0)
	projDisabled := filepath.Join(t.TempDir(), "disabled")
	if err := os.MkdirAll(projDisabled, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{projDisabled}), 0)
	for _, f := range []string{"AGENTS.md", "CLAUDE.md"} {
		testutil.AssertFileNotExists(t, filepath.Join(projDisabled, f))
	}
}

func TestInitUpdateAgentsFileWithConfirmation(t *testing.T) {
	testutil.SetupEnv(t)

	promptPath := testutil.WriteFile(t, filepath.Join(t.TempDir(), "prompt.md"), "# V1\nOld rules.\n")
	testutil.AssertExitCode(t, config.Run([]string{"agents-file", "CLAUDE.md"}), 0)
	testutil.AssertExitCode(t, config.Run([]string{"agents-template", promptPath}), 0)

	proj := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{proj}), 0)

	newContent := "# V2\nUpdated rules.\n"
	testutil.WriteFile(t, promptPath, newContent)
	agentsDst := filepath.Join(proj, "CLAUDE.md")

	testutil.AssertExitCode(t, Run([]string{proj, "--update", "--dry-run"}), 0)
	if got := testutil.ReadFile(t, agentsDst); got != "# V1\nOld rules.\n" {
		t.Fatalf("--dry-run must not modify CLAUDE.md, got %q", got)
	}

	testutil.FeedStdin(t, "n\n")
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	if got := testutil.ReadFile(t, agentsDst); got != "# V1\nOld rules.\n" {
		t.Fatalf("declining confirmation must preserve CLAUDE.md, got %q", got)
	}

	testutil.FeedStdin(t, "y\n")
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	if got := testutil.ReadFile(t, agentsDst); got != newContent {
		t.Fatalf("confirming must update CLAUDE.md to %q, got %q", newContent, got)
	}

	testutil.FeedStdin(t, "")
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)

	missingTpl := filepath.Join(t.TempDir(), "missing.md")
	testutil.AssertExitCode(t, config.Run([]string{"agents-template", missingTpl}), 0)
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)

	testutil.WriteFile(t, promptPath, newContent)
	testutil.AssertExitCode(t, config.Run([]string{"agents-template", promptPath}), 0)
	if err := os.Remove(agentsDst); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	testutil.AssertFileNotExists(t, agentsDst)
}

func TestInitErrorPathsLegacyUpgradeAndMissingTemplate(t *testing.T) {
	testutil.SetupEnv(t)

	regularFile := testutil.WriteFile(t, filepath.Join(t.TempDir(), "not-a-dir.txt"), "x")
	cliCases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"missing_target", []string{filepath.Join(t.TempDir(), "does-not-exist")}, 1},
		{"file_as_target", []string{regularFile}, 1},
		{"extra_arg", []string{".", "extra"}, 1},
	}
	for _, tc := range cliCases {
		t.Run("CLI/"+tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	noMK := t.TempDir()
	testutil.AssertExitCode(t, Run([]string{noMK, "--update", "--dry-run"}), 0)
	testutil.AssertFileNotExists(t, filepath.Join(noMK, "Makefile"))
	testutil.AssertExitCode(t, Run([]string{noMK, "--update"}), 0)
	testutil.AssertFileExists(t, filepath.Join(noMK, "Makefile"))

	malformedDir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(malformedDir, "Makefile"), adopt.ManagedStartMarker+"\ninclude $(RETA_BASE)\n")
	testutil.AssertExitCode(t, Run([]string{malformedDir, "--update"}), 1)

	testutil.AssertExitCode(t, config.Run([]string{"agents-file", "AGENTS.md"}), 0)
	testutil.AssertExitCode(t, config.Run([]string{"agents-template", filepath.Join(t.TempDir(), "missing.md")}), 0)
	proj := t.TempDir()
	testutil.AssertExitCode(t, Run([]string{proj}), 0)
	if data := testutil.ReadFile(t, filepath.Join(proj, "AGENTS.md")); len(data) != 0 {
		t.Fatalf("expected empty AGENTS.md fallback when template missing, got len=%d", len(data))
	}
}

func TestInitUpdateExportIgnoreSections(t *testing.T) {
	testutil.SetupEnv(t)

	proj := t.TempDir()
	testutil.WriteFile(t, filepath.Join(proj, "Makefile"), "include $(RETA_BASE)\n")
	testutil.WriteFile(t, filepath.Join(proj, retasign.SignFilename), "RETA*rid111222333444r\ntemplate="+retasign.CurrentTemplateVersion()+"\n")

	ignorePath := filepath.Join(proj, ".exportignore")
	testutil.AssertExitCode(t, Run([]string{proj, "--update", "--dry-run"}), 0)
	testutil.AssertFileNotExists(t, ignorePath)
	testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
	testutil.AssertFileExists(t, ignorePath)

	cases := []struct {
		name  string
		input string
		check func(t *testing.T, got string)
	}{
		{
			name:  "missing_all_headings",
			input: "build.log\n",
			check: func(t *testing.T, got string) {
				iDet := strings.Index(got, "# DETAILED")
				iRule := strings.Index(got, "build.log")
				iHid := strings.Index(got, "# HIDDEN")
				iInc := strings.Index(got, "# INCLUDE")
				if !(iDet == 0 && iDet < iRule && iRule < iHid && iHid < iInc) {
					t.Fatalf("unexpected section order:\n%s", got)
				}
			},
		},
		{
			name:  "missing_detailed_only",
			input: "# HIDDEN\n.env\n# INCLUDE\n*.godot\n",
			check: func(t *testing.T, got string) {
				if !strings.HasPrefix(got, "# DETAILED") || !strings.Contains(got, "# HIDDEN\n.env") {
					t.Fatalf("expected # DETAILED prepended:\n%s", got)
				}
			},
		},
		{
			name:  "missing_hidden_only",
			input: "# DETAILED\nlogs/\n# INCLUDE\n*.godot\n",
			check: func(t *testing.T, got string) {
				if !strings.HasPrefix(got, "# DETAILED\nlogs/") || !strings.Contains(got, "# HIDDEN") {
					t.Fatalf("expected # HIDDEN appended:\n%s", got)
				}
			},
		},
		{
			name:  "missing_include_only",
			input: "# DETAILED\nlogs/\n# HIDDEN\n.env\n",
			check: func(t *testing.T, got string) {
				if !strings.HasPrefix(got, "# DETAILED\nlogs/") || !strings.Contains(got, "# INCLUDE") {
					t.Fatalf("expected # INCLUDE appended:\n%s", got)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.WriteFile(t, ignorePath, tc.input)
			testutil.AssertExitCode(t, Run([]string{proj, "--update"}), 0)
			tc.check(t, testutil.ReadFile(t, ignorePath))
		})
	}
}

func TestInitIdempotencyAndNestedAgents(t *testing.T) {
	testutil.SetupEnv(t)

	testutil.AssertExitCode(t, config.Run([]string{"agents-file", "docs/AGENTS.md"}), 0)

	proj := t.TempDir()
	existingMK := "include $(RETA_BASE)\ncustom:\n\t@echo ok\n"
	mkPath := testutil.WriteFile(t, filepath.Join(proj, "Makefile"), existingMK)
	existingSig := "RETA*rid999888777666r\ntemplate=0.1.0\n"
	sigPath := testutil.WriteFile(t, filepath.Join(proj, retasign.SignFilename), existingSig)

	testutil.AssertExitCode(t, Run([]string{proj, "--convert"}), 0)
	testutil.AssertFileNotExists(t, mkPath+".bak")
	if got := testutil.ReadFile(t, mkPath); got != existingMK {
		t.Fatalf("reta Makefile must not be re-converted, got:\n%s", got)
	}
	if got := testutil.ReadFile(t, sigPath); got != existingSig {
		t.Fatalf("existing .retasign must not be overwritten, got:\n%s", got)
	}

	nestedAgents := filepath.Join(proj, "docs", "AGENTS.md")
	testutil.AssertFileExists(t, nestedAgents)
	testutil.WriteFile(t, nestedAgents, "keep me")
	testutil.AssertExitCode(t, Run([]string{proj}), 0)
	if got := testutil.ReadFile(t, nestedAgents); got != "keep me" {
		t.Fatalf("existing nested agents file must not be overwritten, got %q", got)
	}

	legacyProj := t.TempDir()
	testutil.WriteFile(t, filepath.Join(legacyProj, "Makefile"), "include $(RETA_BASE)\napp:\n\t@echo app\n")
	testutil.AssertExitCode(t, Run([]string{legacyProj, "--update", "--no-backup"}), 0)
	upgraded := testutil.ReadFile(t, filepath.Join(legacyProj, "Makefile"))
	testutil.AssertContains(t, upgraded, adopt.ManagedStartMarker)
	testutil.AssertContains(t, upgraded, "app:\n\t@echo app")
}
