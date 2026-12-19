package exporter

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestExportCLIWrapperAndIntegration(t *testing.T) {
	testutil.SetupEnv(t)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"unexpected_pos", []string{"unexpected"}, 2},
		{"bad_warn_mb", []string{"--warn-mb", "nan"}, 2},
		{"bad_max_size", []string{"--max-size", "badsize"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	root := t.TempDir()
	testutil.WriteFile(t, filepath.Join(root, ".retaexport"), "##HIDDEN\nsecret.py\n##INCLUDE\n*.custom\n")
	testutil.WriteFile(t, filepath.Join(root, "app.py"), "print('ok')\n")
	testutil.WriteFile(t, filepath.Join(root, "secret.py"), "print('hidden')\n")
	testutil.WriteFile(t, filepath.Join(root, "data.custom"), "custom=1\n")
	testutil.WriteFile(t, filepath.Join(root, "app_test.py"), "def test_x(): pass\n")

	testutil.AssertExitCode(t, Run([]string{"-r", root}), 1)
	if _, err := retasign.WriteSignature(root); err != nil {
		t.Fatal(err)
	}

	testutil.AssertExitCode(t, Run([]string{"-r", root, "--code"}), 0)
	outPath := filepath.Join(root, "exports", "project_export.md")
	exported := testutil.ReadFile(t, outPath)
	testutil.AssertContains(t, exported, "print('ok')")
	testutil.AssertContains(t, exported, "custom=1")
	testutil.AssertNotContains(t, exported, "print('hidden')")
	testutil.AssertNotContains(t, exported, "app_test.py")

	testutil.FeedStdin(t, "y\n")
	testutil.AssertExitCode(t, Run([]string{"-r", root, "--clean-exports"}), 0)
	testutil.AssertFileNotExists(t, outPath)
}

func TestSubsystemExportNamespaceScaffoldCompleteAndDiagnose(t *testing.T) {
	testutil.SetupEnv(t)

	root := testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature(root); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(root, "app.py"), "print('ok')\n")
	testutil.WriteFile(t, filepath.Join(root, "app_test.py"), "print('test')\n")
	testutil.WriteFile(t, filepath.Join(root, "README.md"), "# Project Docs\n")

	desc := Subsystem()
	res, err := desc.Scaffold(subsystem.ScaffoldRequest{TargetDir: root})
	if err != nil || len(res) != 1 || res[0].Name != ".retaexport" || res[0].Status != subsystem.ScaffoldCreated {
		t.Fatalf("Scaffold(init) = (%+v, %v)", res, err)
	}
	cfgPath := filepath.Join(root, ".retaexport")
	testutil.AssertFileExists(t, cfgPath)
	testutil.AssertContains(t, testutil.ReadFile(t, cfgPath), "# ===RETA*===")
	testutil.AssertContains(t, testutil.ReadFile(t, cfgPath), "# ===========")

	if err := desc.Run(subsystem.Invocation{Command: "export-docs", Args: []string{"-r", root}}); err != nil {
		t.Fatalf("Run(export-docs) failed: %v", err)
	}
	outFile := filepath.Join(root, "exports", "project_export.md")
	docsExported := testutil.ReadFile(t, outFile)
	testutil.AssertContains(t, docsExported, "README.md")
	testutil.AssertNotContains(t, docsExported, "app.py")

	if err := desc.Run(subsystem.Invocation{Command: "export-code", Args: []string{"-r", root}}); err != nil {
		t.Fatalf("Run(export-code) failed: %v", err)
	}
	exported := testutil.ReadFile(t, outFile)
	testutil.AssertContains(t, exported, "app.py")
	testutil.AssertNotContains(t, exported, "app_test.py")

	if err := desc.Run(subsystem.Invocation{Command: "export-clean", Args: []string{"-r", root}}); err != nil {
		t.Fatalf("Run(export-clean) failed: %v", err)
	}

	stale := strings.Join([]string{
		"# ===RETA*===",
		"# stale block",
		"# ===========",
		"",
		"[custom]",
		"HIDDEN tmp/",
	}, "\n") + "\n"
	testutil.WriteFile(t, cfgPath, stale)
	updRes, updErr := desc.Scaffold(subsystem.ScaffoldRequest{TargetDir: root, IsUpdate: true})
	if updErr != nil || len(updRes) != 1 || updRes[0].Status != subsystem.ScaffoldUpdated {
		t.Fatalf("Scaffold(update) = (%+v, %v)", updRes, updErr)
	}
	updatedCfg := testutil.ReadFile(t, cfgPath)
	testutil.AssertContains(t, updatedCfg, "DO NOT EDIT THIS BLOCK")
	testutil.AssertContains(t, updatedCfg, "[custom]\nHIDDEN tmp/")
	testutil.AssertNotContains(t, updatedCfg, "# stale block")

	dirComp := desc.Complete(subsystem.CompletionRequest{Words: []string{"--dir", ""}, ArgIndex: 3, Prev: "--dir"})
	if len(dirComp) != 1 || dirComp[0] != subsystem.CompleteDirsDirective {
		t.Fatalf("Complete(--dir) = %v, want [%s]", dirComp, subsystem.CompleteDirsDirective)
	}
	fileComp := desc.Complete(subsystem.CompletionRequest{Words: []string{"-o", ""}, ArgIndex: 3, Prev: "-o"})
	if len(fileComp) != 1 || fileComp[0] != subsystem.CompleteFilesDirective {
		t.Fatalf("Complete(-o) = %v, want [%s]", fileComp, subsystem.CompleteFilesDirective)
	}
	fmtComp := desc.Complete(subsystem.CompletionRequest{Words: []string{"--format", "t"}, ArgIndex: 3, Prev: "--format"})
	if len(fmtComp) != 1 || fmtComp[0] != "tiered" {
		t.Fatalf("Complete(--format t) = %v, want [tiered]", fmtComp)
	}

	testutil.WriteFile(t, filepath.Join(root, "assets", "icon.png"), "png")
	testutil.WriteFile(t, filepath.Join(root, ".retaexport"), strings.Join([]string{
		"##HIDDEN",
		".env",
		"##NEWTREE assets",
		"assets/",
		"##NEW app",
		"##TREE assets",
		"##HIDDEN",
		"README.md",
	}, "\n")+"\n")
	if err := desc.Run(subsystem.Invocation{Command: "export-app", Args: []string{"-r", root}}); err != nil {
		t.Fatalf("Run(export-app) failed: %v", err)
	}
	appOut := testutil.ReadFile(t, filepath.Join(root, "exports", "export_app.md"))
	testutil.AssertContains(t, appOut, "## Tree: `assets`")
	testutil.AssertContains(t, appOut, "[1 .png · 3 bytes]")
	testutil.AssertContains(t, appOut, "app.py")

	if err := desc.Run(subsystem.Invocation{Command: "export-assets", Args: []string{"-r", root}}); err != nil {
		t.Fatalf("Run(export-assets) failed: %v", err)
	}
	treeOut := testutil.ReadFile(t, filepath.Join(root, "exports", "tree_assets.md"))
	testutil.AssertContains(t, treeOut, "# Project Tree")
	testutil.AssertContains(t, treeOut, "[1 .png · 3 bytes]")

	diags := desc.Diagnose(subsystem.DoctorContext{})
	if len(diags) == 0 {
		t.Fatal("expected non-empty diagnostics inside signed project")
	}
	for _, d := range diags {
		if d.Status == subsystem.StatusFail {
			t.Fatalf("unexpected diagnostic failure: %+v", d)
		}
	}
}
