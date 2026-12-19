package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestIsOnPath(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+other)

	if !isOnPath(dir) {
		t.Fatalf("expected %s to be detected on PATH", dir)
	}
	if isOnPath(filepath.Join(dir, "missing")) {
		t.Fatal("expected missing dir not to be on PATH")
	}
	if runtime.GOOS == "windows" && !isOnPath(strings.ToUpper(dir)) {
		t.Fatal("expected Windows PATH check to be case-insensitive")
	}
}

func TestEnsureBaseMK(t *testing.T) {
	plainRoot := t.TempDir()
	if err := EnsureBaseMK(plainRoot); err != nil {
		t.Fatalf("EnsureBaseMK(plain) failed: %v", err)
	}

	embedded := []struct {
		rel  string
		want string
	}{
		{"base.mk", reta.BaseMK},
		{"test.sh", reta.TestSH},
		{"check.sh", reta.CheckSH},
	}
	for _, tc := range embedded {
		if got := testutil.ReadFile(t, filepath.Join(plainRoot, "lib", tc.rel)); got != tc.want {
			t.Fatalf("written lib/%s does not match embedded asset", tc.rel)
		}
	}

	gitRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gitRoot, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	customPath := testutil.WriteFile(t, filepath.Join(gitRoot, "lib", "base.mk"), "custom\n")
	if err := EnsureBaseMK(gitRoot); err != nil {
		t.Fatalf("EnsureBaseMK(git) failed: %v", err)
	}
	if after := testutil.ReadFile(t, customPath); after != "custom\n" {
		t.Fatalf("EnsureBaseMK must not overwrite git-managed base.mk, got %q", after)
	}
}

func TestDoctorRunFlagsAndFix(t *testing.T) {
	home := testutil.SetupEnv(t)

	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown", []string{"--unknown"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	err, out := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	testutil.AssertExitCode(t, err, 1)
	testutil.AssertContains(t, out, "~/.reta missing")
	testutil.AssertContains(t, out, "Summary:")

	err, fixOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"--fix"}) })
	if err != nil {
		var exitErr *cli.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("unexpected error from Run(--fix): %v", err)
		}
	}
	testutil.AssertContains(t, fixOut, "Ensured ~/.reta/lib/base.mk")
	for _, rel := range []string{"base.mk", "test.sh", "check.sh"} {
		testutil.AssertFileExists(t, filepath.Join(home, ".reta", "lib", rel))
	}

	binDir := t.TempDir()
	binName := "reta"
	if runtime.GOOS == "windows" {
		binName = "reta.exe"
	}
	binPath := testutil.WriteFile(t, filepath.Join(binDir, binName), "fake")
	if chmodErr := os.Chmod(binPath, 0o755); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, healthyOut := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	for _, want := range []string{"reta on PATH", "~/.reta exists", "lib/base.mk"} {
		testutil.AssertContains(t, healthyOut, want)
	}
}

func TestDoctorBrokenSymlinkDetection(t *testing.T) {
	home := testutil.SetupEnv(t)

	retaRoot := filepath.Join(home, ".reta")
	if err := os.Symlink(filepath.Join(home, "nonexistent-target"), retaRoot); err != nil {
		t.Skipf("symlink creation not permitted: %v", err)
	}

	err, out := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	testutil.AssertExitCode(t, err, 1)
	testutil.AssertContains(t, out, "~/.reta symlink is broken")
}

func TestDoctorDetectsShellHookInBashrc(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix bashrc check skipped on Windows")
	}
	home := testutil.SetupEnv(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "eval \"$(reta shell-init)\"\n")

	_, out := testutil.CaptureStdoutErr(t, func() error { return Run(nil) })
	testutil.AssertContains(t, out, "rcd hook configured in .bashrc")
}

func TestDoctorCheckIntegrationsLocalModulesAndParity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX wrapper script test skipped on Windows")
	}
	testutil.SetupEnv(t)

	ws := t.TempDir()
	retaRoot := filepath.Join(ws, "reta-toolkit")
	sysDir := filepath.Join(ws, "reta-system")
	testutil.WriteFile(t, filepath.Join(sysDir, "go.mod"), "module github.com/eraygdev/reta-system\n")
	testutil.WriteFile(t, filepath.Join(retaRoot, "go.mod"), strings.Join([]string{
		"module github.com/eraygdev/reta-toolkit",
		"replace (",
		"\tgithub.com/eraygdev/reta-system => ../reta-system",
		"\tgithub.com/eraygdev/reta-export => ../reta-export",
		")",
	}, "\n"))

	binPath := testutil.WriteFile(t, filepath.Join(t.TempDir(), "reta"), strings.Join([]string{
		"#!/bin/sh",
		`case "$1" in`,
		`  apply|port|clean) exit 0 ;;`,
		`  export) [ "${RETA_INTERNAL:-}" = "1" ] && exit 0 || exit 1 ;;`,
		`  *) exit 1 ;;`,
		"esac",
	}, "\n"))
	if err := os.Chmod(binPath, 0o755); err != nil {
		t.Fatal(err)
	}

	var dc doctorCounter
	out := testutil.CaptureStdout(t, func() {
		checkIntegrations(&dc, retaRoot, binPath)
	})
	testutil.AssertContains(t, out, "local module reta-system -> ../reta-system")
	testutil.AssertContains(t, out, "local module reta-export missing")
	testutil.AssertContains(t, out, "port wrapper parity (reta-system)")
	testutil.AssertContains(t, out, "clean wrapper parity (reta-system)")
	testutil.AssertContains(t, out, "apply wrapper parity (reta-apply)")
	testutil.AssertContains(t, out, "export wrapper parity (reta-export)")
	if dc.fail != 1 {
		t.Fatalf("expected exactly 1 failure for missing ../reta-export, got ok=%d warn=%d fail=%d", dc.ok, dc.warn, dc.fail)
	}
}
