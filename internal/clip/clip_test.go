package clip

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func setupClipEnv(t *testing.T) (home string, copied *string) {
	t.Helper()
	home = testutil.SetupEnv(t)

	var buf string
	origWrite := clipboardWrite
	clipboardWrite = func(text string) error {
		buf = text
		return nil
	}
	t.Cleanup(func() {
		clipboardWrite = origWrite
	})
	return home, &buf
}

func setupClipFileMock(t *testing.T) *[]string {
	t.Helper()
	var files []string
	origFiles := clipboardWriteFiles
	clipboardWriteFiles = func(absPaths []string) error {
		files = append([]string{}, absPaths...)
		return nil
	}
	t.Cleanup(func() {
		clipboardWriteFiles = origFiles
	})
	return &files
}

func TestSetCopyShowListAndRemove(t *testing.T) {
	_, copied := setupClipEnv(t)

	testutil.AssertExitCode(t, Run([]string{"set", "test=Write unit tests where a=b"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "review", "Check edge cases"}), 0)

	testutil.AssertExitCode(t, Run([]string{"test"}), 0)
	if *copied != "Write unit tests where a=b" {
		t.Fatalf("copied = %q, want %q", *copied, "Write unit tests where a=b")
	}

	err, shown := testutil.CaptureStdoutErr(t, func() error {
		return Run([]string{"show", "review"})
	})
	testutil.AssertExitCode(t, err, 0)
	if shown != "Check edge cases\n" {
		t.Fatalf("shown = %q, want %q", shown, "Check edge cases\n")
	}

	testutil.AssertExitCode(t, Run([]string{"list"}), 0)
	testutil.AssertExitCode(t, Run([]string{"rm", "review"}), 0)
	testutil.AssertExitCode(t, Run([]string{"review"}), 1)
}

func TestFileReferenceReadsLiveContentAndOneOffFile(t *testing.T) {
	_, copied := setupClipEnv(t)

	promptDir := t.TempDir()
	promptFile := testutil.WriteFile(t, filepath.Join(promptDir, "unit_test.md"), "Version 1\n")

	testutil.AssertExitCode(t, Run([]string{"set", "tp", "--file", promptFile}), 0)
	testutil.AssertExitCode(t, Run([]string{"tp"}), 0)
	if *copied != "Version 1\n" {
		t.Fatalf("copied v1 = %q", *copied)
	}

	testutil.WriteFile(t, promptFile, "Version 2\n")
	testutil.AssertExitCode(t, Run([]string{"tp"}), 0)
	if *copied != "Version 2\n" {
		t.Fatalf("copied v2 = %q", *copied)
	}

	oneOffFile := testutil.WriteFile(t, filepath.Join(promptDir, "instant.txt"), "Instant copy")
	testutil.AssertExitCode(t, Run([]string{"--file", oneOffFile}), 0)
	if *copied != "Instant copy" {
		t.Fatalf("one-off copied = %q", *copied)
	}
}

func TestStdinInteractiveAndValidationErrors(t *testing.T) {
	_, copied := setupClipEnv(t)

	testutil.FeedStdin(t, "Line 1\nLine 2\n")
	testutil.AssertExitCode(t, Run([]string{"set", "multi", "--stdin"}), 0)
	testutil.AssertExitCode(t, Run([]string{"multi"}), 0)
	if *copied != "Line 1\nLine 2" {
		t.Fatalf("stdin copied = %q", *copied)
	}

	*copied = ""
	testutil.FeedStdin(t, "1\n")
	testutil.AssertExitCode(t, Run(nil), 0)
	if *copied != "Line 1\nLine 2" {
		t.Fatalf("interactive copied = %q", *copied)
	}

	testutil.FeedStdin(t, "q\n")
	testutil.AssertExitCode(t, Run(nil), 0)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"help_long", []string{"--help"}, 0},
		{"help_short", []string{"-h"}, 0},
		{"help_sub", []string{"help"}, 0},
		{"set_help", []string{"set", "--help"}, 0},
		{"desc_help", []string{"desc", "--help"}, 0},
		{"reserved_set", []string{"set", "set=invalid"}, 2},
		{"reserved_desc", []string{"set", "desc=invalid"}, 2},
		{"name_too_long", []string{"set", "thirteenchars=invalid"}, 2},
		{"name_with_space", []string{"set", "bad name", "val"}, 2},
		{"empty_value", []string{"set", "empty="}, 2},
		{"file_and_stdin", []string{"set", "both", "--file", "a.txt", "--stdin"}, 2},
		{"file_and_inline", []string{"set", "dup", "inline", "--file", "a.txt"}, 2},
		{"file_is_dir", []string{"set", "dirtest", "--file", t.TempDir()}, 2},
		{"one_off_file_extra_arg", []string{"--file", "a.txt", "extra"}, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}
}

func TestDescriptionsAndTerminalTruncation(t *testing.T) {
	setupClipEnv(t)

	promptFile := testutil.WriteFile(t, filepath.Join(t.TempDir(), "debug.md"), "Inspect logs")

	testutil.AssertExitCode(t, Run([]string{"set", "debug", "--file", promptFile, "--desc", "Find root cause and minimal fix"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "quick", "Short prompt"}), 0)

	testutil.AssertExitCode(t, Run([]string{"set", "debug", "--file", promptFile}), 0)
	err, descOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"desc", "debug"}) })
	testutil.AssertExitCode(t, err, 0)
	if descOut != "Find root cause and minimal fix\n" {
		t.Fatalf("preserved desc = %q", descOut)
	}

	testutil.AssertExitCode(t, Run([]string{"set", "debug", "--desc", "Updated via set --desc"}), 0)
	err, descOut = testutil.CaptureStdoutErr(t, func() error { return Run([]string{"desc", "debug"}) })
	testutil.AssertExitCode(t, err, 0)
	if descOut != "Updated via set --desc\n" {
		t.Fatalf("desc via set --desc = %q", descOut)
	}
	testutil.AssertExitCode(t, Run([]string{"set", "missing", "--desc", "Should fail"}), 1)

	testutil.AssertExitCode(t, Run([]string{"desc", "quick", "Quick helper prompt"}), 0)
	err, descList := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"desc"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, descList, "Quick helper prompt")
	testutil.AssertNotContains(t, descList, "[file]")

	err, compactOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"list"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, compactOut, "Updated via set --desc")
	testutil.AssertNotContains(t, compactOut, "[file]")

	err, verboseOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"list", "-v"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, verboseOut, "[file]")
	testutil.AssertContains(t, verboseOut, "debug.md")

	origWidth := terminalWidth
	terminalWidth = func() int { return 48 }
	t.Cleanup(func() { terminalWidth = origWidth })

	err, narrowOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"list", "-v"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, narrowOut, "...")
	for _, line := range bytes.Split(bytes.TrimSpace([]byte(narrowOut)), []byte("\n")) {
		if len([]rune(string(line))) >= 48 {
			t.Fatalf("line exceeded terminal width 48: %q", string(line))
		}
	}

	testutil.FeedStdin(t, "q\n")
	testutil.AssertExitCode(t, Run([]string{"-v"}), 0)

	testutil.AssertExitCode(t, Run([]string{"set", "debug", "--file", promptFile, "--desc", ""}), 0)
	store, err := loadStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.Prompts["debug"].Desc != "" {
		t.Fatalf("expected cleared desc, got %q", store.Prompts["debug"].Desc)
	}
	testutil.AssertExitCode(t, Run([]string{"desc", "missing", "text"}), 1)
}

func TestClipEdgeCasesAndErrorPaths(t *testing.T) {
	home, copied := setupClipEnv(t)

	for _, args := range [][]string{{"list"}, {"desc"}, nil} {
		testutil.AssertExitCode(t, Run(args), 0)
	}

	dir := t.TempDir()
	binFile := testutil.WriteFile(t, filepath.Join(dir, "bin.dat"), string([]byte{'a', 0, 'b'}))
	emptyFile := testutil.WriteFile(t, filepath.Join(dir, "empty.txt"), "")
	missingFile := filepath.Join(dir, "later.txt")

	for _, tc := range []struct {
		name string
		path string
	}{
		{"binary_file", binFile},
		{"empty_file", emptyFile},
		{"missing_file", missingFile},
	} {
		t.Run("reject_one_off/"+tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run([]string{"--file", tc.path}), 1)
		})
	}

	testutil.AssertExitCode(t, Run([]string{"set", "future", "--file", missingFile}), 0)
	testutil.AssertExitCode(t, Run([]string{"future"}), 1)

	testutil.FeedStdin(t, "Piped via dash\n")
	testutil.AssertExitCode(t, Run([]string{"set", "pipe", "-"}), 0)
	testutil.AssertExitCode(t, Run([]string{"pipe"}), 0)
	if *copied != "Piped via dash" {
		t.Fatalf("copied = %q, want %q", *copied, "Piped via dash")
	}
	testutil.FeedStdin(t, "\n")
	testutil.AssertExitCode(t, Run([]string{"set", "emptypipe", "--stdin"}), 2)

	*copied = ""
	testutil.FeedStdin(t, "pipe\n")
	testutil.AssertExitCode(t, Run(nil), 0)
	if *copied != "Piped via dash" {
		t.Fatalf("interactive by-name copied = %q", *copied)
	}
	testutil.FeedStdin(t, "999\n")
	testutil.AssertExitCode(t, Run(nil), 1)

	testutil.AssertExitCode(t, Run([]string{"desc", "pipe=Equals desc"}), 0)
	err, descVal := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"desc", "pipe"}) })
	testutil.AssertExitCode(t, err, 0)
	if descVal != "Equals desc\n" {
		t.Fatalf("desc = %q, want %q", descVal, "Equals desc\n")
	}
	testutil.AssertExitCode(t, Run([]string{"desc", "pipe", ""}), 0)

	errCases := []struct {
		name string
		args []string
		code int
	}{
		{"desc_extra_arg", []string{"desc", "pipe=x", "extra"}, 2},
		{"set_extra_arg", []string{"set", "a=b", "extra"}, 2},
		{"set_reserved_help", []string{"set", "help=reserved"}, 2},
		{"set_leading_dash", []string{"set", "-bad=dash"}, 2},
		{"show_missing_arg", []string{"show"}, 2},
		{"show_unknown", []string{"show", "nope"}, 1},
		{"rm_missing_arg", []string{"rm"}, 2},
		{"rm_unknown", []string{"rm", "nope"}, 1},
		{"copy_extra_arg", []string{"a", "b"}, 2},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	testutil.WriteFile(t, filepath.Join(home, ".config", "reta", PromptsFilename), "{corrupt")
	testutil.AssertExitCode(t, Run([]string{"list"}), 1)
}

func TestClipExportExportsAndReservedNames(t *testing.T) {
	testutil.EnterTempDir(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	_, copiedText := setupClipEnv(t)
	copiedFiles := setupClipFileMock(t)

	testutil.AssertExitCode(t, Run([]string{"set", "export=blocked"}), 2)
	testutil.AssertExitCode(t, Run([]string{"set", "exports=blocked"}), 2)

	testutil.AssertExitCode(t, Run([]string{"export"}), 1)
	testutil.AssertExitCode(t, Run([]string{"exports"}), 1)

	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}

	testutil.AssertExitCode(t, Run([]string{"export"}), 1)
	testutil.AssertExitCode(t, Run([]string{"exports"}), 1)

	rootExp := testutil.WriteFile(t, filepath.Join(dir, "project_export.md"), "# Root Export\n")
	testutil.AssertExitCode(t, Run([]string{"export"}), 0)
	if !reflect.DeepEqual(*copiedFiles, []string{rootExp}) {
		t.Fatalf("copiedFiles = %v, want [%s]", *copiedFiles, rootExp)
	}

	exportsDir := filepath.Join(dir, "exports")
	expExtra := testutil.WriteFile(t, filepath.Join(exportsDir, "extra.md"), "# Extra Export\n")
	oldTime := time.Now().Add(-time.Minute)
	if chtErr := os.Chtimes(expExtra, oldTime, oldTime); chtErr != nil {
		t.Fatal(chtErr)
	}
	expMain := testutil.WriteFile(t, filepath.Join(exportsDir, "project_export.md"), "# Main Export\n")
	testutil.WriteFile(t, filepath.Join(exportsDir, ".DS_Store"), "junk")

	testutil.AssertExitCode(t, Run([]string{"export"}), 0)
	if !reflect.DeepEqual(*copiedFiles, []string{expMain}) {
		t.Fatalf("copiedFiles = %v, want [%s]", *copiedFiles, expMain)
	}

	testutil.AssertExitCode(t, Run([]string{"export", "-t"}), 0)
	if *copiedText != "# Main Export\n" {
		t.Fatalf("copiedText = %q, want %q", *copiedText, "# Main Export\n")
	}

	*copiedFiles = nil
	testutil.AssertExitCode(t, Run([]string{"exports"}), 0)
	wantMulti := []string{expExtra, expMain}
	if !reflect.DeepEqual(*copiedFiles, wantMulti) {
		t.Fatalf("exports copiedFiles = %v, want %v", *copiedFiles, wantMulti)
	}

	testutil.AssertExitCode(t, Run([]string{"export", "unexpected"}), 2)
	testutil.AssertExitCode(t, Run([]string{"exports", "unexpected"}), 2)
}

func TestClipBoundaryAliasesAndClipboardErrors(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	_, copied := setupClipEnv(t)
	setupClipFileMock(t)

	maxName := "twelvechars!"
	testutil.AssertExitCode(t, Run([]string{"set", maxName + "=exact boundary"}), 0)
	testutil.AssertExitCode(t, Run([]string{"ls"}), 0)

	err, shown := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"get", maxName}) })
	testutil.AssertExitCode(t, err, 0)
	if shown != "exact boundary\n" {
		t.Fatalf("get alias output = %q, want %q", shown, "exact boundary\n")
	}

	testutil.AssertExitCode(t, Run([]string{"remove", maxName}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", maxName + "=again"}), 0)
	testutil.AssertExitCode(t, Run([]string{"delete", maxName}), 0)
	testutil.AssertExitCode(t, Run([]string{maxName}), 1)

	for _, args := range [][]string{
		{"list", "--help"},
		{"show", "--help"},
		{"rm", "--help"},
		{"export", "--help"},
		{"exports", "--help"},
	} {
		testutil.AssertExitCode(t, Run(args), 0)
	}

	if _, _, readErr := readPromptFile(dir); readErr == nil {
		t.Fatal("expected readPromptFile on directory to fail")
	}

	if _, signErr := retasign.WriteSignature(dir); signErr != nil {
		t.Fatal(signErr)
	}
	exportsDir := filepath.Join(dir, "exports")
	if mkErr := os.MkdirAll(exportsDir, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	testutil.AssertExitCode(t, Run([]string{"exports"}), 1)
	testutil.AssertExitCode(t, Run([]string{"export", "--file", filepath.Join(dir, "missing.md")}), 1)

	customExp := testutil.WriteFile(t, filepath.Join(dir, "custom.md"), "Custom Export")
	testutil.AssertExitCode(t, Run([]string{"export", "--file", customExp, "-t"}), 0)
	if *copied != "Custom Export" {
		t.Fatalf("copied = %q, want %q", *copied, "Custom Export")
	}

	testutil.AssertExitCode(t, Run([]string{"set", "fail=boom"}), 0)
	clipboardWrite = func(string) error { return errors.New("write failed") }
	clipboardWriteFiles = func([]string) error { return errors.New("files failed") }
	testutil.AssertExitCode(t, Run([]string{"fail"}), 1)
	testutil.AssertExitCode(t, Run([]string{"--file", customExp}), 1)
	testutil.AssertExitCode(t, Run([]string{"export", "-f", customExp, "-t"}), 1)
	testutil.AssertExitCode(t, Run([]string{"export", "-f", customExp}), 1)

	testutil.WriteFile(t, filepath.Join(exportsDir, "a.md"), "A")
	testutil.AssertExitCode(t, Run([]string{"exports"}), 1)
}

func TestReadSystemClipboardAndSetValidation(t *testing.T) {
	setupClipEnv(t)

	origRead := clipboardRead
	t.Cleanup(func() { clipboardRead = origRead })

	clipboardRead = func() (string, error) { return "copied from os", nil }
	got, err := ReadSystemClipboard()
	if err != nil || got != "copied from os" {
		t.Fatalf("ReadSystemClipboard() = (%q, %v), want (\"copied from os\", nil)", got, err)
	}

	clipboardRead = func() (string, error) { return "", errors.New("clipboard down") }
	if _, err := ReadSystemClipboard(); err == nil {
		t.Fatal("expected ReadSystemClipboard error to propagate")
	}

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"set_no_args", []string{"set"}, 2},
		{"set_empty_text", []string{"set", "onlyname"}, 2},
		{"set_stdin_and_equals", []string{"set", "a=b", "--stdin"}, 2},
		{"export_bad_flag", []string{"export", "--unknown"}, 2},
		{"exports_bad_flag", []string{"exports", "--unknown"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}
}

func TestClipRuneBoundaryTruncationAndExportsPreview(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	setupClipEnv(t)
	copiedFiles := setupClipFileMock(t)

	if got := truncateRunes("abcdef", 3); got != "abc" {
		t.Fatalf("truncateRunes(abcdef, 3) = %q, want abc", got)
	}
	if got := fitFieldToTerminal("12345678901234567890", 30, 35); got != "1234567890123..." {
		t.Fatalf("fitFieldToTerminal narrow clamp = %q", got)
	}

	twelveRunes := "ğüşıöçĞÜŞİÖÇ"
	thirteenRunes := twelveRunes + "x"
	testutil.AssertExitCode(t, Run([]string{"set", twelveRunes + "=utf8 ok"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", thirteenRunes + "=too long"}), 2)

	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}
	exportsDir := filepath.Join(dir, "exports")
	for _, name := range []string{"f1.md", "f2.md", "f3.md", "f4.md", "f5.md", "f6.md"} {
		testutil.WriteFile(t, filepath.Join(exportsDir, name), name)
	}
	err, expOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"exports"}) })
	testutil.AssertExitCode(t, err, 0)
	if len(*copiedFiles) != 6 {
		t.Fatalf("expected 6 copied export files, got %d", len(*copiedFiles))
	}
	testutil.AssertContains(t, expOut, "... and 1 more")
}

func TestPromptOrderSubcommandAndSorting(t *testing.T) {
	setupClipEnv(t)

	err, emptyOrderOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"order"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, emptyOrderOut, "No saved prompts")

	testutil.AssertExitCode(t, Run([]string{"set", "zeta=Zeta prompt"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "second=Second", "--order", "2"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "first", "First", "-o", "1"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "alpha=Alpha prompt"}), 0)

	store, err := loadStore()
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"first", "second", "alpha", "zeta"}
	if got := sortedNames(store); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("sortedNames() = %v, want %v", got, wantOrder)
	}

	err, verboseOut := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"list", "-v"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, verboseOut, "[text #1]")
	testutil.AssertContains(t, verboseOut, "[text #2]")

	err, orderList := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"order"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, orderList, "(unset)")
	testutil.AssertContains(t, orderList, "1")

	err, getFirst := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"order", "first"}) })
	testutil.AssertExitCode(t, err, 0)
	if getFirst != "1\n" {
		t.Fatalf("order first = %q, want 1\\n", getFirst)
	}

	err, getAlpha := testutil.CaptureStdoutErr(t, func() error { return Run([]string{"order", "alpha"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, getAlpha, "(no order)")

	testutil.AssertExitCode(t, Run([]string{"order", "alpha", "3"}), 0)
	testutil.AssertExitCode(t, Run([]string{"order", "zeta=4"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "zeta", "--order", "1"}), 0)
	store, err = loadStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.Prompts["alpha"].Order != 3 || store.Prompts["zeta"].Order != 1 || store.Prompts["zeta"].Value != "Zeta prompt" {
		t.Fatalf("unexpected store after order updates: %+v", store.Prompts)
	}

	testutil.AssertExitCode(t, Run([]string{"order", "alpha", "0"}), 0)
	testutil.AssertExitCode(t, Run([]string{"set", "zeta", "-o", ""}), 0)
	store, err = loadStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.Prompts["alpha"].Order != 0 || store.Prompts["zeta"].Order != 0 {
		t.Fatalf("expected cleared orders, got alpha=%d zeta=%d", store.Prompts["alpha"].Order, store.Prompts["zeta"].Order)
	}

	errCases := []struct {
		name string
		args []string
		code int
	}{
		{"order_help", []string{"order", "--help"}, 0},
		{"order_missing_prompt", []string{"order", "nope", "1"}, 1},
		{"set_meta_missing_prompt", []string{"set", "nope", "--order", "1"}, 1},
		{"order_zero_rejected_as_negative", []string{"order", "alpha", "-1"}, 2},
		{"order_non_numeric", []string{"order", "alpha", "abc"}, 2},
		{"order_equals_extra", []string{"order", "alpha=1", "extra"}, 2},
		{"order_extra_pos", []string{"order", "alpha", "1", "extra"}, 2},
		{"set_invalid_order", []string{"set", "bad", "text", "--order", "abc"}, 2},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}
	if hasStringFlag([]string{"set", "x", "--", "--order", "1"}, "order", "o") {
		t.Fatal("hasStringFlag must stop scanning at --")
	}
}
