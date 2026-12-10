package ui

import (
	"bytes"
	"io"
	"path/filepath"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestColorsAndForceColor(t *testing.T) {
	cases := []struct {
		name          string
		noColor       string
		forceColor    string
		clicolorForce string
		wantANSI      bool
	}{
		{"no_color_disables", "1", "", "", false},
		{"force_color_enables_when_no_color_empty", "", "1", "", true},
		{"clicolor_force_enables_when_no_color_empty", "", "", "1", true},
		{"no_color_overrides_force_color", "1", "1", "1", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tc.noColor)
			t.Setenv("FORCE_COLOR", tc.forceColor)
			t.Setenv("CLICOLOR_FORCE", tc.clicolorForce)
			p := Colors()
			hasANSI := p.Green != "" && p.Reset != ""
			if hasANSI != tc.wantANSI {
				t.Fatalf("Colors() hasANSI=%v, want %v (%+v)", hasANSI, tc.wantANSI, p)
			}
		})
	}
}

func TestHintsConfigAndEnvOverrides(t *testing.T) {
	cases := []struct {
		name      string
		cfgBody   string
		envHints  string
		wantHints bool
	}{
		{"defaults", "", "", true},
		{"config_off", "hints=off\r\n", "", false},
		{"config_with_spaces", "hints = off\n", "", false},
		{"env_overrides_config", "hints=off\n", "on", true},
		{"env_truthy_1", "", "1", true},
		{"env_truthy_true", "", "true", true},
		{"env_truthy_YES", "", "YES", true},
		{"env_falsy_0", "", "0", false},
		{"env_falsy_false", "", "false", false},
		{"env_falsy_NO", "", "NO", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := testutil.SetTempHome(t)
			t.Setenv("RETA_HINTS", tc.envHints)

			if tc.cfgBody != "" {
				testutil.WriteFile(t, filepath.Join(home, ".config", "reta", "config"), tc.cfgBody)
			}
			if got := HintsEnabled(); got != tc.wantHints {
				t.Fatalf("HintsEnabled() = %v, want %v", got, tc.wantHints)
			}
		})
	}
}

func TestReadLineAndConfirmYesSequentialStdin(t *testing.T) {
	testutil.FeedStdin(t, "first\r\nyes\nno\n")

	line, err := ReadLine()
	if err != nil || line != "first" {
		t.Fatalf("ReadLine() = (%q, %v), want (%q, nil)", line, err, "first")
	}
	if !ConfirmYes(io.Discard, "") {
		t.Fatal("expected first ConfirmYes to read 'yes'")
	}
	if ConfirmYes(io.Discard, "") {
		t.Fatal("expected second ConfirmYes to read 'no'")
	}
}

func TestReadLineEOFAndConfirmYesAliases(t *testing.T) {
	testutil.FeedStdin(t, "YES\ny\nY\n\npartial-no-newline")

	var promptBuf bytes.Buffer
	if !ConfirmYes(&promptBuf, "Proceed? ") {
		t.Fatal("expected YES to return true")
	}
	if promptBuf.String() != "Proceed? " {
		t.Fatalf("prompt output = %q, want %q", promptBuf.String(), "Proceed? ")
	}
	if !ConfirmYes(io.Discard, "") {
		t.Fatal("expected 'y' to return true")
	}
	if !ConfirmYes(io.Discard, "") {
		t.Fatal("expected 'Y' to return true")
	}
	if ConfirmYes(io.Discard, "") {
		t.Fatal("expected empty line to return false")
	}

	line, err := ReadLine()
	if err != nil || line != "partial-no-newline" {
		t.Fatalf("ReadLine() before EOF = (%q, %v), want (%q, nil)", line, err, "partial-no-newline")
	}
	empty, eofErr := ReadLine()
	if eofErr != io.EOF || empty != "" {
		t.Fatalf("ReadLine() at EOF = (%q, %v), want (\"\", io.EOF)", empty, eofErr)
	}
	if ConfirmYes(io.Discard, "") {
		t.Fatal("expected EOF ConfirmYes to return false")
	}
}

func TestNextStepsAndPrintDim(t *testing.T) {
	testutil.SetTempHome(t)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("RETA_HINTS", "")

	if emptyOut := testutil.CaptureStdout(t, func() { NextSteps(nil) }); emptyOut != "" {
		t.Fatalf("expected empty output for nil NextSteps, got %q", emptyOut)
	}

	out := testutil.CaptureStdout(t, func() {
		NextSteps([]string{"make help", "reta doctor"})
	})
	testutil.AssertContains(t, out, "Next steps:")
	testutil.AssertContains(t, out, "make help")

	t.Setenv("RETA_HINTS", "off")
	if suppressed := testutil.CaptureStdout(t, func() { NextSteps([]string{"make help"}) }); suppressed != "" {
		t.Fatalf("expected empty output when hints disabled, got %q", suppressed)
	}

	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "1")
	var buf bytes.Buffer
	PrintDim(&buf, "Note: test message")
	if got := buf.String(); got != "  Note: test message\n" {
		t.Fatalf("PrintDim() = %q, want plain indented line", got)
	}
}

func TestStatusPrintersAndPrintError(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	cases := []struct {
		name string
		fn   func(io.Writer, string)
		want string
	}{
		{"StatusOK", StatusOK, "  OK    done\n"},
		{"StatusWarn", StatusWarn, "  WARN  done\n"},
		{"StatusFail", StatusFail, "  FAIL  done\n"},
		{"StatusErr", StatusErr, "  ERR   done\n"},
		{"StatusSkip", StatusSkip, "  skip  done\n"},
		{"PrintError", PrintError, "Error: done\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			tc.fn(&buf, "done")
			if got := buf.String(); got != tc.want {
				t.Fatalf("%s() = %q, want %q", tc.name, got, tc.want)
			}
		})
	}

	var cmdErrBuf bytes.Buffer
	PrintCommandError(&cmdErrBuf, "unknown command 'foo'", "Try: reta help")
	if got := cmdErrBuf.String(); got != "Error: unknown command 'foo'\nTry: reta help\n" {
		t.Fatalf("PrintCommandError() = %q", got)
	}

	var dryBuf bytes.Buffer
	PrintDryRun(&dryBuf, "Makefile", "all:\n\techo ok")
	if got := dryBuf.String(); got != "--- dry run: Makefile ---\nall:\n\techo ok\n--- end ---\n" {
		t.Fatalf("PrintDryRun() = %q", got)
	}

	testutil.SetTempHome(t)
	t.Setenv("RETA_HINTS", "on")
	var stepsBuf bytes.Buffer
	NextStepsTo(&stepsBuf, []string{"reta init"})
	testutil.AssertContains(t, stepsBuf.String(), "Next steps:")
	testutil.AssertContains(t, stepsBuf.String(), "reta init")

	testutil.FeedStdinEOF(t)
	confirmed, eof := ConfirmYesEOF(io.Discard, "")
	if confirmed || !eof {
		t.Fatalf("ConfirmYesEOF(EOF) = (%v, %v), want (false, true)", confirmed, eof)
	}
}
