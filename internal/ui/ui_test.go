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

func TestHintsAndLearnConfigAndEnvOverrides(t *testing.T) {
	cases := []struct {
		name      string
		cfgBody   string
		envHints  string
		envLearn  string
		wantHints bool
		wantLearn bool
	}{
		{"defaults", "", "", "", true, false},
		{"config_off_on", "hints=off\r\nlearn=on\r\n", "", "", false, true},
		{"config_with_spaces", "hints = off\nlearn = on\n", "", "", false, true},
		{"env_overrides_config", "hints=off\nlearn=on\n", "on", "off", true, false},
		{"env_truthy_1", "", "1", "1", true, true},
		{"env_truthy_true", "", "true", "true", true, true},
		{"env_truthy_YES", "", "YES", "YES", true, true},
		{"env_falsy_0", "", "0", "0", false, false},
		{"env_falsy_false", "", "false", "false", false, false},
		{"env_falsy_NO", "", "NO", "NO", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := testutil.SetTempHome(t)
			t.Setenv("RETA_HINTS", tc.envHints)
			t.Setenv("RETA_LEARN", tc.envLearn)

			if tc.cfgBody != "" {
				testutil.WriteFile(t, filepath.Join(home, ".config", "reta", "config"), tc.cfgBody)
			}
			if got := HintsEnabled(); got != tc.wantHints {
				t.Fatalf("HintsEnabled() = %v, want %v", got, tc.wantHints)
			}
			if got := LearnEnabled(); got != tc.wantLearn {
				t.Fatalf("LearnEnabled() = %v, want %v", got, tc.wantLearn)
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
}
