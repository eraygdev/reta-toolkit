package testutil

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/cli"
)

// SilenceStdio suppresses test stdio.
func SilenceStdio(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	logPath := filepath.Join(dir, "stdio.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatalf("failed to create stdio capture file: %v", err)
	}

	origOut := os.Stdout
	origErr := os.Stderr
	os.Stdout = f
	os.Stderr = f

	t.Cleanup(func() {
		os.Stdout = origOut
		os.Stderr = origErr
		_ = f.Close()
		if t.Failed() {
			if data, rErr := os.ReadFile(logPath); rErr == nil {
				if trimmed := strings.TrimSpace(string(data)); trimmed != "" {
					t.Logf("captured stdout/stderr:\n%s", trimmed)
				}
			}
		}
	})
}

// AssertExitCode verifies CLI exit code.
func AssertExitCode(t *testing.T, err error, want int) {
	t.Helper()
	if want == 0 {
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		return
	}
	var exitErr *cli.ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != want {
		t.Fatalf("expected exit code %d, got %v", want, err)
	}
}

// CaptureStdout captures stdout output.
func CaptureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = orig
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String()
}

// CaptureStdoutErr captures stdout and error.
func CaptureStdoutErr(t *testing.T, fn func() error) (error, string) {
	t.Helper()
	var fnErr error
	out := CaptureStdout(t, func() {
		fnErr = fn()
	})
	return fnErr, out
}

// CaptureStderr captures stderr output.
func CaptureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	fn()
	_ = w.Close()
	os.Stderr = orig
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String()
}

// FeedStdin feeds test stdin input.
func FeedStdin(t *testing.T, input string) {
	t.Helper()
	orig := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
	os.Stdin = r
	go func() {
		_, _ = w.Write([]byte(input))
		_ = w.Close()
	}()
}

// FeedStdinEOF closes stdin for EOF.
func FeedStdinEOF(t *testing.T) {
	t.Helper()
	orig := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
	os.Stdin = r
}

// SetTempHome isolates home env vars.
func SetTempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	return home
}

// SetupEnv isolates test environment.
func SetupEnv(t *testing.T) string {
	t.Helper()
	SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "off")
	return SetTempHome(t)
}

// ChdirTemp enters temporary directory.
func ChdirTemp(t *testing.T) string {
	t.Helper()
	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Cleanup(func() { _ = os.Chdir(origWd) })
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	return tmp
}

// EnterTempDir changes into an isolated temporary directory and configures deterministic test env vars.
func EnterTempDir(t *testing.T) string {
	t.Helper()
	tmp := ChdirTemp(t)
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "AppData", "Local"))
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "off")
	return tmp
}

// WriteFile writes test file.
func WriteFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ReadFile reads test file.
func ReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(data)
}

// AssertFileExists asserts file exists.
func AssertFileExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file %s to exist: %v", path, err)
	}
}

// AssertFileNotExists fails the test if path still exists.
func AssertFileNotExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file %s not to exist (stat err=%v)", path, err)
	}
}

// AssertFileNotExists asserts file missing.
func AssertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("expected output to contain %q:\n%s", needle, haystack)
	}
}

// AssertNotContains asserts substring absent.
func AssertNotContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if strings.Contains(haystack, needle) {
		t.Fatalf("expected output not to contain %q:\n%s", needle, haystack)
	}
}

// InitGitRepo initializes test git repository.
func InitGitRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		RunGit(t, dir, args...)
	}
}

// RunGit runs git command.
func RunGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
