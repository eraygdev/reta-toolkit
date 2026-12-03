package retasign

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestGenerateAndRoundTripSignature(t *testing.T) {
	sig, err := GenerateSignature()
	if err != nil {
		t.Fatalf("GenerateSignature failed: %v", err)
	}
	if !regexp.MustCompile(`^RETA\*rid[0-9]{12}r$`).MatchString(sig) {
		t.Fatalf("unexpected signature format: %q", sig)
	}

	dir := t.TempDir()
	id, err := WriteSignature(dir)
	if err != nil {
		t.Fatalf("WriteSignature failed: %v", err)
	}
	if !regexp.MustCompile(`^rid[0-9]{12}r$`).MatchString(id) {
		t.Fatalf("unexpected ID format: %q", id)
	}

	if got := ReadSignatureID(dir); got != id {
		t.Fatalf("ReadSignatureID() = %q, want %q", got, id)
	}
	if gotVer := ReadTemplateVersion(dir); gotVer != CurrentTemplateVersion() {
		t.Fatalf("ReadTemplateVersion() = %q, want %q", gotVer, CurrentTemplateVersion())
	}
}

func TestReadSignatureEdgeCases(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, dir string)
		wantID  string
		wantVer string
	}{
		{
			name:  "missing_file",
			setup: func(t *testing.T, dir string) {},
		},
		{
			name: "directory_instead_of_file",
			setup: func(t *testing.T, dir string) {
				if err := os.Mkdir(filepath.Join(dir, SignFilename), 0o755); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "whitespace_crlf_and_version",
			setup: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, SignFilename), "\n\n  RETA*rid987654321012r  \r\ntemplate=v0.2.0\r\n")
			},
			wantID:  "rid987654321012r",
			wantVer: "0.2.0",
		},
		{
			name: "invalid_content",
			setup: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, SignFilename), "INVALID\n")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)
			if got := ReadSignatureID(dir); got != tc.wantID {
				t.Fatalf("ReadSignatureID() = %q, want %q", got, tc.wantID)
			}
			if tc.wantVer != "" {
				if gotVer := ReadTemplateVersion(dir); gotVer != tc.wantVer {
					t.Fatalf("ReadTemplateVersion() = %q, want %q", gotVer, tc.wantVer)
				}
			}
		})
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a    string
		b    string
		want int
	}{
		{"0.3.0", "0.4.0", -1},
		{"0.10.0", "0.9.0", 1},
		{"v1.2.3", "1.2.3", 0},
		{"1.2", "1.2.0", 0},
		{"1.0.0-rc1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc1", 1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"alpha", "beta", -1},
		{"same", "same", 0},
		{"1.0.0-alpha.1", "1.0.0-alpha.2", -1},
		{"1.0.0-beta", "1.0.0-alpha", 1},
		{"1.0", "1.0.0", 0},
		{"1.2.3.4", "2.0.0", -1},
		{"1.0.0", "bad", -1},
		{"bad", "1.0.0", 1},
	}

	for _, tc := range cases {
		t.Run(tc.a+"_vs_"+tc.b, func(t *testing.T) {
			if got := CompareSemver(tc.a, tc.b); got != tc.want {
				t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestCheckTemplateVersionAndUpdate(t *testing.T) {
	checkCases := []struct {
		name          string
		signContent   string
		wantInstalled string
		wantOutdated  bool
	}{
		{"missing_retasign", "", "", false},
		{"legacy_without_template", "RETA*rid111222333444r\n", "", true},
		{"older_version", "RETA*rid111222333444r\ntemplate=0.0.1\n", "0.0.1", true},
		{"exact_match", "RETA*rid111222333444r\ntemplate=" + CurrentTemplateVersion() + "\n", CurrentTemplateVersion(), false},
		{"newer_version_no_downgrade", "RETA*rid111222333444r\ntemplate=99.0.0\n", "99.0.0", false},
	}

	for _, tc := range checkCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.signContent != "" {
				testutil.WriteFile(t, filepath.Join(dir, SignFilename), tc.signContent)
			}
			installed, _, outdated := CheckTemplateVersion(dir)
			if outdated != tc.wantOutdated || installed != tc.wantInstalled {
				t.Fatalf("CheckTemplateVersion() = (installed=%q, outdated=%v), want (%q, %v)", installed, outdated, tc.wantInstalled, tc.wantOutdated)
			}
		})
	}

	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, SignFilename), "RETA*rid111222333444r\ntemplate=99.0.0\n")

	id, prev, changed, err := UpdateSignatureVersion(dir, CurrentTemplateVersion())
	if err != nil {
		t.Fatalf("UpdateSignatureVersion failed: %v", err)
	}
	if !changed || id != "rid111222333444r" || prev != "99.0.0" {
		t.Fatalf("unexpected UpdateSignatureVersion result: id=%q prev=%q changed=%v", id, prev, changed)
	}
	if _, _, outdated := CheckTemplateVersion(dir); outdated {
		t.Fatal("updated .retasign must no longer be outdated")
	}

	if _, _, changedAgain, err := UpdateSignatureVersion(dir, CurrentTemplateVersion()); err != nil || changedAgain {
		t.Fatalf("expected no-op UpdateSignatureVersion, got changed=%v err=%v", changedAgain, err)
	}

	freshDir := t.TempDir()
	newID, prevEmpty, created, err := UpdateSignatureVersion(freshDir, CurrentTemplateVersion())
	if err != nil || !created || prevEmpty != "" || !regexp.MustCompile(`^rid[0-9]{12}r$`).MatchString(newID) {
		t.Fatalf("unexpected fresh UpdateSignatureVersion: id=%q prev=%q created=%v err=%v", newID, prevEmpty, created, err)
	}
}

func TestFormatAndWarnOutdatedNotice(t *testing.T) {
	testutil.SilenceStdio(t)
	t.Setenv("NO_COLOR", "1")

	formatCases := []struct {
		name      string
		installed string
		current   string
		wantParts []string
	}{
		{"legacy_empty", "", "0.4.0", []string{"outdated", "reta init --update"}},
		{"versioned", "0.3.0", "0.4.0", []string{"v0.3.0", "v0.4.0", "reta init --update"}},
	}
	for _, tc := range formatCases {
		t.Run("FormatOutdatedNotice/"+tc.name, func(t *testing.T) {
			msg := FormatOutdatedNotice(tc.installed, tc.current)
			for _, part := range tc.wantParts {
				testutil.AssertContains(t, msg, part)
			}
		})
	}

	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, SignFilename), "RETA*rid111222333444r\ntemplate=0.0.1\n")

	var warned bool
	errOut := testutil.CaptureStderr(t, func() { warned = WarnIfOutdated(dir) })
	if !warned {
		t.Fatalf("expected warning for outdated .retasign, errOut=%q", errOut)
	}
	testutil.AssertContains(t, errOut, "v0.0.1")
	testutil.AssertContains(t, errOut, "reta init --update")

	if _, _, _, err := UpdateSignatureVersion(dir, CurrentTemplateVersion()); err != nil {
		t.Fatal(err)
	}
	var warnedAfter bool
	errOutAfter := testutil.CaptureStderr(t, func() { warnedAfter = WarnIfOutdated(dir) })
	if warnedAfter || errOutAfter != "" {
		t.Fatalf("expected no warning when up to date, got warned=%v errOut=%q", warnedAfter, errOutAfter)
	}
}

func TestRequireSignatureAndPath(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	if err := RequireSignature(dir); err == nil {
		t.Fatal("expected error for unsigned dir")
	} else {
		testutil.AssertContains(t, err.Error(), "reta init")
	}

	sub := filepath.Join(dir, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RequireSignatureForPath(sub); err == nil {
		t.Fatal("expected error when neither subdir nor cwd has .retasign")
	}

	if _, err := WriteSignature(dir); err != nil {
		t.Fatal(err)
	}
	if err := RequireSignature(dir); err != nil {
		t.Fatalf("RequireSignature failed after signing: %v", err)
	}
	if err := RequireSignatureForPath(sub); err != nil {
		t.Fatalf("RequireSignatureForPath(sub) should accept signed cwd: %v", err)
	}

	sibling := filepath.Join(filepath.Dir(dir), "unsigned-sibling")
	if mkErr := os.MkdirAll(sibling, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if err := RequireSignatureForPath(sibling); err == nil {
		t.Fatal("RequireSignatureForPath must reject unsigned directory outside cwd")
	}
}
