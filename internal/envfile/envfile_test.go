package envfile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
	"golang.org/x/crypto/bcrypt"
)

func TestParseEnvFileCRLFQuotesAndDuplicates(t *testing.T) {
	p := testutil.WriteFile(t, filepath.Join(t.TempDir(), ".env"),
		"# header\r\nexport APP_NAME=\"my app\"\r\nSINGLE='val'\r\nDUP=first\r\nDUP=second\r\n")

	parsed, err := parseEnvFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Values["APP_NAME"] != "my app" {
		t.Fatalf("APP_NAME = %q", parsed.Values["APP_NAME"])
	}
	if parsed.Values["SINGLE"] != "val" {
		t.Fatalf("SINGLE = %q", parsed.Values["SINGLE"])
	}
	if parsed.Values["DUP"] != "second" {
		t.Fatalf("expected last duplicate to win, got %q", parsed.Values["DUP"])
	}
	if len(parsed.Duplicates) != 1 || parsed.Duplicates[0] != "DUP" {
		t.Fatalf("expected DUP in Duplicates, got %v", parsed.Duplicates)
	}
}

func TestRunInitEnvAndEnvSubcommands(t *testing.T) {
	testutil.SilenceStdio(t)
	testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature("."); err != nil {
		t.Fatal(err)
	}

	example := strings.Join([]string{
		"APP_KEY=GENERATE_SECRET # random key",
		"export MODE=production",
		"EMPTY_KEY=",
		"QUOTED=\"hello world\"",
	}, "\r\n") + "\r\n"
	testutil.WriteFile(t, ".env.example", example)

	testutil.AssertExitCode(t, RunInitEnv([]string{"--dry-run"}), 0)
	testutil.AssertFileNotExists(t, ".env")

	testutil.AssertExitCode(t, RunInitEnv(nil), 0)
	testutil.AssertExitCode(t, RunInitEnv(nil), 1)
	testutil.AssertExitCode(t, RunInitEnv([]string{"--force"}), 0)

	txt := testutil.ReadFile(t, ".env")
	testutil.AssertNotContains(t, txt, "GENERATE_SECRET")
	testutil.AssertContains(t, txt, "export MODE=production")

	testutil.AssertExitCode(t, RunEnv([]string{"check"}), 1)
	testutil.AssertExitCode(t, RunEnv([]string{"diff"}), 0)
	testutil.AssertExitCode(t, RunEnv([]string{"list", "--show"}), 0)

	example += "NEW_SECRET=GENERATE_SECRET\nCOMMENTED= # ignored comment\n"
	testutil.WriteFile(t, ".env.example", example)
	testutil.AssertExitCode(t, RunEnv([]string{"diff"}), 1)
	testutil.AssertExitCode(t, RunEnv([]string{"sync"}), 0)

	synced := testutil.ReadFile(t, ".env")
	testutil.AssertContains(t, synced, "NEW_SECRET=")
	testutil.AssertNotContains(t, synced, "GENERATE_SECRET")
	testutil.AssertNotContains(t, synced, "# ignored comment")
}

func TestInlineCommentsQuotedValuesAndUrls(t *testing.T) {
	testutil.SilenceStdio(t)
	testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature("."); err != nil {
		t.Fatal(err)
	}

	example := strings.Join([]string{
		"PORT=8080 # server port",
		`COLOR="#ffffff" # hex color`,
		"DOC_URL=https://example.com#section",
		"EMPTY_COMMENTED= # fill later",
		`QUOTED_SECRET="GENERATE_SECRET"`,
	}, "\n") + "\n"
	testutil.WriteFile(t, ".env.example", example)

	testutil.AssertExitCode(t, RunInitEnv(nil), 0)
	initOut := testutil.ReadFile(t, ".env")
	for _, want := range []string{
		"PORT=8080 # server port\n",
		`COLOR="#ffffff" # hex color` + "\n",
		"DOC_URL=https://example.com#section\n",
		"EMPTY_COMMENTED=\n",
		`QUOTED_SECRET="GENERATE_SECRET"`,
	} {
		testutil.AssertContains(t, initOut, want)
	}

	testutil.AssertExitCode(t, RunEnv([]string{"check"}), 1)

	testutil.WriteFile(t, ".env", "EMPTY_COMMENTED=ok\n")
	testutil.AssertExitCode(t, RunEnv([]string{"sync"}), 0)

	synced := testutil.ReadFile(t, ".env")
	for _, want := range []string{
		"PORT=8080\n",
		`COLOR="#ffffff"` + "\n",
		"DOC_URL=https://example.com#section\n",
		`QUOTED_SECRET="GENERATE_SECRET"`,
	} {
		testutil.AssertContains(t, synced, want)
	}
	testutil.AssertNotContains(t, synced, "# server port")
	testutil.AssertNotContains(t, synced, "# hex color")
}

func TestEnvErrorPathsMaskingDryRunAndBOM(t *testing.T) {
	testutil.SilenceStdio(t)
	testutil.EnterTempDir(t)

	cliCases := []struct {
		name string
		fn   func([]string) error
		args []string
		code int
	}{
		{"init_env_help", RunInitEnv, []string{"--help"}, 0},
		{"init_env_extra", RunInitEnv, []string{"extra"}, 2},
		{"init_env_unsigned", RunInitEnv, nil, 1},
		{"env_no_args", RunEnv, nil, 0},
		{"env_help", RunEnv, []string{"--help"}, 0},
		{"env_unknown", RunEnv, []string{"unknown"}, 2},
		{"env_extra", RunEnv, []string{"check", "extra"}, 2},
		{"env_unsigned", RunEnv, []string{"check"}, 1},
	}
	for _, tc := range cliCases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, tc.fn(tc.args), tc.code)
		})
	}

	if _, signErr := retasign.WriteSignature("."); signErr != nil {
		t.Fatal(signErr)
	}
	testutil.AssertExitCode(t, RunEnv([]string{"check"}), 1)

	testutil.FeedStdinEOF(t)
	testutil.WriteFile(t, ".env.example", "\xef\xbb\xbfADMIN_PASS=AUTO_HASH\nLONG=secret123\nTINY=ab\nEMPTY=\n")
	testutil.AssertExitCode(t, RunInitEnv([]string{"-i", ".env.example", "-o", ".env"}), 0)
	testutil.AssertContains(t, testutil.ReadFile(t, ".env"), "ADMIN_PASS=\n")

	err, listOut := testutil.CaptureStdoutErr(t, func() error { return RunEnv([]string{"list"}) })
	testutil.AssertExitCode(t, err, 0)
	for _, want := range []string{"***", "*", "(empty)"} {
		testutil.AssertContains(t, listOut, want)
	}
	testutil.AssertNotContains(t, listOut, "secret123")

	testutil.WriteFile(t, ".env.example", "ADMIN_PASS=ok\nLONG=secret123\nTINY=ab\nEMPTY=filled\nNEW_VAR=1\n")
	err, dryOut := testutil.CaptureStdoutErr(t, func() error { return RunEnv([]string{"sync", "--dry-run"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, dryOut, "NEW_VAR=1")
	testutil.AssertNotContains(t, testutil.ReadFile(t, ".env"), "NEW_VAR")

	testutil.AssertExitCode(t, RunEnv([]string{"sync"}), 0)
	testutil.AssertExitCode(t, RunEnv([]string{"sync"}), 0)
	testutil.WriteFile(t, ".env", "ADMIN_PASS=ok\nLONG=secret123\nTINY=ab\nEMPTY=filled\nNEW_VAR=1\n")
	testutil.AssertExitCode(t, RunEnv([]string{"check"}), 0)

	testutil.WriteFile(t, ".env", "# only comment\n")
	testutil.AssertExitCode(t, RunEnv([]string{"list"}), 1)

	hashed, err := hashPassword("my-secret-pw")
	if err != nil {
		t.Fatalf("hashPassword failed: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hashed), []byte("my-secret-pw")); err != nil {
		t.Fatalf("bcrypt verification failed: %v", err)
	}
}

func TestSplitEnvValueDuplicatesAndGitignoreWarn(t *testing.T) {
	testutil.SilenceStdio(t)
	dir := testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}

	splitCases := []struct {
		name      string
		raw       string
		wantVal   string
		wantClean string
		wantQ     bool
	}{
		{"empty", "   ", "", "", false},
		{"escaped_double_quotes", ` "hello \"world\" # keep" # trailing`, `hello \"world\" # keep`, `"hello \"world\" # keep"`, true},
		{"single_quotes_with_hash", " 'foo#bar' # comment", "foo#bar", "'foo#bar'", true},
		{"unclosed_quote", ` "abc`, `"abc`, `"abc`, false},
		{"inline_comment", " 8080 # port", "8080", "8080", false},
	}
	for _, tc := range splitCases {
		t.Run("splitEnvValue/"+tc.name, func(t *testing.T) {
			val, clean, isQ := splitEnvValue(tc.raw)
			if val != tc.wantVal || clean != tc.wantClean || isQ != tc.wantQ {
				t.Fatalf("splitEnvValue(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.raw, val, clean, isQ, tc.wantVal, tc.wantClean, tc.wantQ)
			}
		})
	}

	testutil.WriteFile(t, ".gitignore", "dist/\n")
	testutil.WriteFile(t, "custom.example", "A=1\nA=2\nB=\n")
	err, initWarn := testutil.CaptureStdoutErr(t, func() error {
		return RunInitEnv([]string{"-i", "custom.example", "-o", "custom.env"})
	})
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, initWarn, ".env is not in .gitignore")

	testutil.WriteFile(t, "custom.env", "A=1\nA=2\nB=\n")
	err, chkOut := testutil.CaptureStdoutErr(t, func() error {
		return RunEnv([]string{"check", "--env", "custom.env", "--example", "custom.example"})
	})
	testutil.AssertExitCode(t, err, 1)
	testutil.AssertContains(t, chkOut, "duplicate keys")
	testutil.AssertContains(t, chkOut, "Empty")

	testutil.WriteFile(t, "custom.env", "A=2\nB=ok\n")
	testutil.AssertExitCode(t, RunEnv([]string{"check", "--env", "custom.env", "--example", "custom.example"}), 0)
	testutil.AssertExitCode(t, RunEnv([]string{"diff", "--env", "custom.env", "--example", "custom.example"}), 0)
}

func TestResolveEnvMarkerInteractiveAndMissingEnvFile(t *testing.T) {
	testutil.SilenceStdio(t)
	dir := testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}

	testutil.FeedStdin(t, "my-api-key\n\n")
	val, kind, err := resolveEnvMarker("API_KEY", "", true)
	if err != nil || val != "my-api-key" || kind != "prompt" {
		t.Fatalf("resolveEnvMarker(non-empty) = (%q, %q, %v)", val, kind, err)
	}
	skippedVal, skippedKind, err := resolveEnvMarker("OPT_KEY", "", true)
	if err != nil || skippedVal != "" || skippedKind != "prompt" {
		t.Fatalf("resolveEnvMarker(empty) = (%q, %q, %v)", skippedVal, skippedKind, err)
	}

	genVal, genKind, err := resolveEnvMarker("APP_KEY", "GENERATE_SECRET", false)
	if err != nil || genKind != "secret" || len(genVal) != 64 {
		t.Fatalf("resolveEnvMarker(GENERATE_SECRET) = (%q, %q, %v)", genVal, genKind, err)
	}
	staticVal, staticKind, err := resolveEnvMarker("STATIC", "hello", false)
	if err != nil || staticVal != "hello" || staticKind != "" {
		t.Fatalf("resolveEnvMarker(static) = (%q, %q, %v)", staticVal, staticKind, err)
	}

	testutil.WriteFile(t, ".env.example", "APP_NAME=demo\n")
	testutil.AssertExitCode(t, RunEnv([]string{"check"}), 1)
}

func TestMaskingThresholdNoTrailingNewlineSyncAndNonKVInit(t *testing.T) {
	testutil.SilenceStdio(t)
	dir := testutil.EnterTempDir(t)
	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}

	testutil.WriteFile(t, ".env.example", "LEN3=abc\nLEN4=abcd\nSTANDALONE_LINE\n")
	testutil.AssertExitCode(t, RunInitEnv(nil), 0)
	initText := testutil.ReadFile(t, ".env")
	testutil.AssertContains(t, initText, "STANDALONE_LINE\n")

	err, listOut := testutil.CaptureStdoutErr(t, func() error { return RunEnv([]string{"list"}) })
	testutil.AssertExitCode(t, err, 0)
	testutil.AssertContains(t, listOut, "LEN3")
	testutil.AssertContains(t, listOut, " *\n")
	testutil.AssertContains(t, listOut, " ***\n")

	testutil.WriteFile(t, ".env", "LEN3=abc")
	testutil.WriteFile(t, ".env.example", "LEN3=abc\nAPPENDED=ok\n")
	testutil.AssertExitCode(t, RunEnv([]string{"sync"}), 0)
	if got := testutil.ReadFile(t, ".env"); got != "LEN3=abc\nAPPENDED=ok\n" {
		t.Fatalf("synced .env without trailing newline = %q", got)
	}
}
