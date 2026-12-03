package hook

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestHookInstallStatusRemoveFromSubdir(t *testing.T) {
	testutil.SetupEnv(t)
	repo := testutil.ChdirTemp(t)

	testutil.AssertExitCode(t, Run([]string{"install"}), 1)

	testutil.InitGitRepo(t, repo)
	testutil.AssertExitCode(t, Run([]string{"install"}), 1)
	if _, err := retasign.WriteSignature(repo); err != nil {
		t.Fatal(err)
	}

	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(sub); err != nil {
		t.Fatal(err)
	}

	testutil.AssertExitCode(t, Run([]string{"install"}), 0)
	hookFile := filepath.Join(repo, ".git", "hooks", "pre-commit")
	testutil.AssertFileExists(t, hookFile)
	testutil.AssertExitCode(t, Run([]string{"status"}), 0)
	testutil.AssertContains(t, testutil.ReadFile(t, hookFile), "check-secrets --staged")

	testutil.AssertExitCode(t, Run([]string{"remove"}), 0)
	testutil.AssertFileNotExists(t, hookFile)
}

func TestHookFlagsAndExistingNonRetaHook(t *testing.T) {
	testutil.SetupEnv(t)

	cliCases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"invalid_action", []string{"invalid"}, 2},
		{"extra_arg", []string{"install", "extra"}, 2},
	}
	for _, tc := range cliCases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	repo := testutil.ChdirTemp(t)
	testutil.InitGitRepo(t, repo)
	if _, err := retasign.WriteSignature(repo); err != nil {
		t.Fatal(err)
	}

	hookFile := testutil.WriteFile(t, filepath.Join(repo, ".git", "hooks", "pre-commit"), "#!/bin/sh\necho custom-hook\n")
	if err := os.Chmod(hookFile, 0o755); err != nil {
		t.Fatal(err)
	}

	err, stOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"status"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, stOut, "Inactive")

	testutil.AssertExitCode(t, Run([]string{"remove"}), 0)
	if got := testutil.ReadFile(t, hookFile); got != "#!/bin/sh\necho custom-hook\n" {
		t.Fatal("remove must not delete foreign pre-commit hook")
	}

	testutil.FeedStdin(t, "n\n")
	testutil.AssertExitCode(t, Run([]string{"install"}), 0)
	if got := testutil.ReadFile(t, hookFile); got != "#!/bin/sh\necho custom-hook\n" {
		t.Fatal("declining overwrite must keep existing hook")
	}

	testutil.FeedStdin(t, "y\n")
	testutil.AssertExitCode(t, Run([]string{"install"}), 0)
	testutil.AssertContains(t, testutil.ReadFile(t, hookFile), "check-secrets --staged")

	testutil.FeedStdinEOF(t)
	testutil.AssertExitCode(t, Run([]string{"install"}), 0)
	testutil.AssertContains(t, testutil.ReadFile(t, hookFile), "check-secrets --staged")
}
