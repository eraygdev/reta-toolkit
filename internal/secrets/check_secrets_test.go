package secrets

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestIsSensitivePathAndBinaryDetection(t *testing.T) {
	pathCases := []struct {
		path string
		want bool
	}{
		{".env", true},
		{".env.local", true},
		{".env.production", true},
		{".env.staging", true},
		{"server.pem", true},
		{"priv.key", true},
		{"cert.p12", true},
		{"cert.pfx", true},
		{"id_rsa", true},
		{"id_ed25519", true},
		{"id_ecdsa", true},
		{".env.example", false},
		{".env.sample", false},
		{".env.template", false},
		{"project_export.md", false},
		{"project_export.txt", false},
		{"main.go", false},
	}
	for _, tc := range pathCases {
		t.Run("isSensitivePath/"+tc.path, func(t *testing.T) {
			if got := isSensitivePath(tc.path); got != tc.want {
				t.Fatalf("isSensitivePath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}

	if !fsutil.IsBinaryBytes([]byte{'a', 'b', 0, 'c'}) {
		t.Fatal("expected NUL byte to mark binary data")
	}
	if fsutil.IsBinaryBytes([]byte("plain utf8 text\n")) {
		t.Fatal("expected plain text not to be binary")
	}
}

func TestScanTextAndIgnoreMarker(t *testing.T) {
	openai := "sk-proj-" + "abcdefghijklmnopqrstuvwxyz1234"
	aws := "AKIA" + "IOSFODNN7EXAMPLE"
	gemini := "AIza" + "SyDummyKeyForExampleTemplate1234567"

	src := "KEY1 = \"" + openai + "\"\r\n" +
		"KEY2 = \"" + aws + "\" # check-secrets: ignore\r\n" +
		"KEY3 = \"" + gemini + "\"\r\n"

	findings := scanText("app.py", src)
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings, got %+v", findings)
	}
	if findings[0].Line != 1 || findings[1].Line != 3 {
		t.Fatalf("unexpected line numbers: %+v", findings)
	}
}

func TestRunStagedFromSubdirectory(t *testing.T) {
	testutil.SilenceStdio(t)
	root := testutil.EnterTempDir(t)
	testutil.InitGitRepo(t, root)

	testutil.WriteFile(t, ".gitignore", ".env\n")
	secretLine := "TOKEN=\"" + "ghp_" + "1234567890abcdef1234567890abcdef1234" + "\"\n"
	testutil.WriteFile(t, filepath.Join("sub", "cfg.py"), secretLine)
	testutil.RunGit(t, root, "add", ".gitignore", "sub/cfg.py")

	if _, err := retasign.WriteSignature(root); err != nil {
		t.Fatal(err)
	}

	if err := os.Chdir(filepath.Join(root, "sub")); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{"--staged"}), 1)

	testutil.WriteFile(t, filepath.Join(root, ".gitignore"), "/.env\n")
	if ok, _ := checkGitignore(root, true); !ok {
		t.Fatal("expected root /.env rule to satisfy checkGitignore")
	}

	testutil.RunGit(t, root, "rm", "--cached", "-q", "sub/cfg.py")
	testutil.WriteFile(t, filepath.Join(root, ".env"), "SECRET=123\n")
	testutil.RunGit(t, root, "add", "-f", ".env")
	testutil.AssertExitCode(t, Run([]string{"--staged"}), 1)

	testutil.RunGit(t, root, "rm", "--cached", "-q", ".env")
	testutil.WriteFile(t, filepath.Join(root, "sub", "clean.py"), "print('ok')\n")
	testutil.RunGit(t, root, "add", "sub/clean.py")
	testutil.AssertExitCode(t, Run([]string{"--staged"}), 0)

	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run(nil), 0)

	testutil.RunGit(t, root, "add", "-f", ".env")
	testutil.AssertExitCode(t, Run(nil), 1)
}

func TestCheckSecretsFlagsNonGitPatternsAndGitignore(t *testing.T) {
	testutil.SilenceStdio(t)

	cliCases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--bad"}, 2},
		{"extra_arg", []string{"extra"}, 2},
	}
	for _, tc := range cliCases {
		t.Run("CLI/"+tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	dir := testutil.EnterTempDir(t)
	testutil.AssertExitCode(t, Run(nil), 1)
	testutil.AssertExitCode(t, Run([]string{"--staged"}), 1)
	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}

	testutil.WriteFile(t, filepath.Join(dir, ".gitignore"), ".env*\n")
	testutil.WriteFile(t, filepath.Join(dir, "node_modules", "pkg", "leak.js"), "const k = 'sk-ant-api03-12345678901234567890';\n")
	testutil.WriteFile(t, filepath.Join(dir, "blob.bin"), string([]byte{0, 's', 'k', '-', 'a', 'n', 't', '-', '1', '2', '3'}))
	testutil.WriteFile(t, filepath.Join(dir, "clean.py"), "print('safe')\n")
	testutil.AssertExitCode(t, Run(nil), 0)

	if ok, _ := checkGitignore(dir, false); !ok {
		t.Fatal("expected .env* rule in .gitignore to satisfy checkGitignore")
	}
	testutil.WriteFile(t, filepath.Join(dir, ".gitignore"), "dist/\n")
	if ok, _ := checkGitignore(dir, false); ok {
		t.Fatal("expected dist/ only .gitignore to fail checkGitignore")
	}

	testutil.WriteFile(t, filepath.Join(dir, "leaked.txt"), "-----BEGIN OPENSSH PRIVATE KEY-----\n")
	testutil.AssertExitCode(t, Run(nil), 1)

	patternSamples := []struct {
		name  string
		token string
	}{
		{"private_key", "-----BEGIN RSA PRIVATE KEY-----"},
		{"openai_legacy", "sk-" + "1234567890abcdefghijklmnop"},
		{"anthropic", "sk-ant-" + "1234567890abcdefghij"},
		{"github_oauth", "gho_" + "1234567890abcdef1234567890abcdef"},
		{"github_pat", "github_pat_" + "1234567890123456789012345678901"},
		{"slack", "xoxb-" + "1234567890-abcdef"},
		{"stripe_live", "sk_live_" + "1234567890abcdefghij1234"},
	}
	for _, tc := range patternSamples {
		t.Run("pattern/"+tc.name, func(t *testing.T) {
			if findings := scanText("cfg.py", tc.token); len(findings) != 1 {
				t.Fatalf("expected 1 finding for pattern %q, got %+v", tc.name, findings)
			}
		})
	}

	oversized := testutil.WriteFile(t, filepath.Join(dir, "huge.txt"), string(make([]byte, MaxScanBytes+1)))
	findings, err := scanFile(oversized, dir)
	if err != nil || len(findings) != 0 {
		t.Fatalf("expected oversized file to be skipped, got findings=%+v err=%v", findings, err)
	}

	testFilePath := testutil.WriteFile(t, filepath.Join(dir, "scanner_test.go"), "const k = \"sk-proj-1234567890abcdefghijklmnop\";\n")
	testFindings, err := scanFile(testFilePath, dir)
	if err != nil || len(testFindings) != 0 {
		t.Fatalf("expected test file to be skipped by secret scanner, got findings=%+v err=%v", testFindings, err)
	}

	missingFindings, err := scanFile(filepath.Join(dir, "deleted.py"), dir)
	if err != nil || len(missingFindings) != 0 {
		t.Fatalf("expected missing file to return nil findings, got %+v err=%v", missingFindings, err)
	}

	if rmErr := os.Remove(filepath.Join(dir, ".gitignore")); rmErr != nil {
		t.Fatal(rmErr)
	}
	if rmLeakErr := os.Remove(filepath.Join(dir, "leaked.txt")); rmLeakErr != nil {
		t.Fatal(rmLeakErr)
	}
	runErr, warnOut := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	testutil.AssertExitCode(t, runErr, 0)
	testutil.AssertContains(t, warnOut, ".gitignore not found")

	gitSubRoot := t.TempDir()
	testutil.InitGitRepo(t, gitSubRoot)
	if _, err := retasign.WriteSignature(gitSubRoot); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(gitSubRoot, "nested")
	testutil.WriteFile(t, filepath.Join(gitSubRoot, ".gitignore"), ".env*\n")
	testutil.WriteFile(t, filepath.Join(subDir, "ok.py"), "print('ok')\n")
	testutil.WriteFile(t, filepath.Join(gitSubRoot, ".env.local"), "SECRET=1\n")
	testutil.RunGit(t, gitSubRoot, "add", ".gitignore", "nested/ok.py")
	if chErr := os.Chdir(subDir); chErr != nil {
		t.Fatal(chErr)
	}
	testutil.AssertExitCode(t, Run([]string{"--staged"}), 0)

	testutil.RunGit(t, gitSubRoot, "add", "-f", ".env.local")
	testutil.AssertExitCode(t, Run([]string{"--staged"}), 1)
}

func TestWorkingTreeKeyFilesAndStagedSkips(t *testing.T) {
	testutil.SilenceStdio(t)

	nonGit := testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature(nonGit); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(nonGit, ".gitignore"), ".env\n")
	testutil.WriteFile(t, filepath.Join(nonGit, "keys", "id_rsa"), "dummy\n")

	err, keyOut := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	testutil.AssertExitCode(t, err, 1)
	testutil.AssertContains(t, keyOut, "Sensitive key file(s) found")
	testutil.AssertContains(t, keyOut, "keys/id_rsa")

	gitDir := testutil.EnterTempDir(t)
	testutil.InitGitRepo(t, gitDir)
	if _, err := retasign.WriteSignature(gitDir); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, ".gitignore", ".env\n")
	testutil.WriteFile(t, ".env.example", "OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwxyz1234\n")
	testutil.WriteFile(t, "helper_test.go", "package main\nconst k = \"sk-proj-abcdefghijklmnopqrstuvwxyz1234\"\n")
	testutil.WriteFile(t, "blob.bin", string([]byte{0, 's', 'k', '-', 'p', 'r', 'o', 'j', '-', '1', '2', '3'}))
	testutil.RunGit(t, gitDir, "add", ".gitignore", ".env.example", "helper_test.go", "blob.bin")

	testutil.AssertExitCode(t, Run([]string{"--staged"}), 0)
}
