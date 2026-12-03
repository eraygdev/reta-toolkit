package apply

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/config"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/testutil"
)

func TestDetectLanguageAndHasElision(t *testing.T) {
	langCases := []struct {
		file  string
		fence string
		want  string
	}{
		{"cmd/app/main.go", "", "go"},
		{"src/app.tsx", "", "tsx"},
		{"Makefile", "", "makefile"},
		{"Dockerfile", "", "dockerfile"},
		{"Containerfile", "", "dockerfile"},
		{"notes.unknown", "Rust", "rust"},
		{"README", "", "plaintext"},
	}
	for _, tc := range langCases {
		t.Run("DetectLanguage/"+tc.file, func(t *testing.T) {
			if got := DetectLanguage(tc.file, tc.fence); got != tc.want {
				t.Fatalf("DetectLanguage(%q, %q) = %q, want %q", tc.file, tc.fence, got, tc.want)
			}
		})
	}

	elisionCases := []struct {
		name string
		code string
		want bool
	}{
		{"js_existing", "func a() {\n  // ... existing code ...\n}", true},
		{"py_rest", "def a():\n    # ... rest of file\n", true},
		{"bare_comment_dots", "// ...\n", true},
		{"turkish_elision", "... mevcut kod ...\n", true},
		{"normal_spread", "const arr = [...items, 1];\n", false},
		{"plain_code", "return nil\n", false},
	}
	for _, tc := range elisionCases {
		t.Run("HasElision/"+tc.name, func(t *testing.T) {
			if got := HasElision(tc.code); got != tc.want {
				t.Fatalf("HasElision() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseMarkdownFormats(t *testing.T) {
	cases := []struct {
		name string
		md   string
		want []ParsedOp
	}{
		{
			name: "turkish_numbered_find_replace",
			md: strings.Join([]string{
				"### 1. `internal/app.go`",
				"Update `handleSave`:",
				"1. **Bul (Mevcut):**",
				"```go",
				"return 1",
				"```",
				"2. **Değiştir:**",
				"```go",
				"return 2",
				"```",
			}, "\n"),
			want: []ParsedOp{{
				Index:     1,
				FilePath:  "internal/app.go",
				Language:  "go",
				Kind:      OpReplace,
				Find:      "return 1",
				Replace:   "return 2",
				ScopeHint: "handleSave",
			}},
		},
		{
			name: "english_labels_insert_delete_and_full_file",
			md: strings.Join([]string{
				"**File:** `.gitignore`:",
				"Insert After:",
				"```bash",
				"dist/",
				"```",
				"With:",
				"```bash",
				"coverage/",
				"```",
				"",
				"`old.py`",
				"Delete:",
				"```python",
				"dead()",
				"```",
				"",
				"```go:cmd/new.go",
				"package main",
				"```",
				"delete file legacy.txt",
			}, "\n"),
			want: []ParsedOp{
				{Index: 1, FilePath: ".gitignore", Language: "bash", Kind: OpInsertAfter, Find: "dist/", Replace: "coverage/"},
				{Index: 2, FilePath: "old.py", Language: "python", Kind: OpDelete, Find: "dead()"},
				{Index: 3, FilePath: "cmd/new.go", Language: "go", Kind: OpWriteFile, Replace: "package main"},
				{Index: 4, FilePath: "legacy.txt", Language: "plaintext", Kind: OpDeleteFile},
			},
		},
		{
			name: "aider_search_replace_and_elision_in_find",
			md: strings.Join([]string{
				"```python file=src/calc.py",
				"<<<<<<< SEARCH",
				"# ... existing code ...",
				"x = 1",
				"=======",
				"x = 2",
				">>>>>>> REPLACE",
				"```",
			}, "\n"),
			want: []ParsedOp{{
				Index:      1,
				FilePath:   "src/calc.py",
				Language:   "python",
				Kind:       OpReplace,
				Find:       "# ... existing code ...\nx = 1",
				Replace:    "x = 2",
				HasElision: true,
			}},
		},
		{
			name: "unified_diff_multifile_create_modify_delete",
			md: strings.Join([]string{
				"```diff",
				"diff --git a/a.go b/a.go",
				"index 111..222 100644",
				"--- a/a.go",
				"+++ b/a.go",
				"@@ -1,2 +1,2 @@",
				"-old()",
				"+new()",
				" keep()",
				`\ No newline at end of file`,
				"diff --git a/new.go b/new.go",
				"--- /dev/null",
				"+++ b/new.go",
				"@@ -0,0 +1,1 @@",
				"+package newpkg",
				"diff --git a/drop.go b/drop.go",
				"--- a/drop.go",
				"+++ /dev/null",
				"```",
			}, "\n"),
			want: []ParsedOp{
				{Index: 1, FilePath: "a.go", Language: "go", Kind: OpReplace, Find: "old()\nkeep()", Replace: "new()\nkeep()"},
				{Index: 2, FilePath: "new.go", Language: "go", Kind: OpWriteFile, Replace: "package newpkg"},
				{Index: 3, FilePath: "drop.go", Language: "go", Kind: OpDeleteFile},
			},
		},
		{
			name: "unlabeled_pair_and_comment_file_hint",
			md: strings.Join([]string{
				"~~~~js",
				"// file: web/app.js",
				"const a = 1;",
				"~~~~",
				"",
				"```js",
				"const a = 2;",
				"```",
			}, "\n"),
			want: []ParsedOp{{
				Index:      1,
				FilePath:   "web/app.js",
				Language:   "javascript",
				Kind:       OpReplace,
				Find:       "// file: web/app.js\nconst a = 1;",
				Replace:    "const a = 2;",
				IsInferred: true,
				Warnings:   []string{"Unlabeled consecutive code blocks inferred as Find -> Replace pair."},
			}},
		},
		{
			name: "single_line_new_file_headers",
			md: strings.Join([]string{
				"**New File:** `pkg/created.go`",
				"```go",
				"package pkg",
				"```",
				"Yeni Dosya: pkg/tr.go",
				"```go",
				"package pkg",
				"```",
			}, "\n"),
			want: []ParsedOp{
				{Index: 1, FilePath: "pkg/created.go", Language: "go", Kind: OpWriteFile, Replace: "package pkg"},
				{Index: 2, FilePath: "pkg/tr.go", Language: "go", Kind: OpWriteFile, Replace: "package pkg"},
			},
		},
		{
			name: "replace_without_find_fallback",
			md: strings.Join([]string{
				"File: README.md",
				"Replace:",
				"````markdown",
				"# Title",
				"```sh",
				"echo hi",
				"```",
				"````",
			}, "\n"),
			want: []ParsedOp{{
				Index:    1,
				FilePath: "README.md",
				Language: "markdown",
				Kind:     OpWriteFile,
				Replace:  "# Title\n```sh\necho hi\n```",
				Warnings: []string{"Replace block had no preceding Find block; treated as full-file write."},
			}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseMarkdown(tc.md)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseMarkdown() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLocateMatchesTiersAndScopeHint(t *testing.T) {
	fileSrc := strings.Join([]string{
		"package demo",
		"",
		"func (s *svc) first() {",
		"\tval := 1000",
		"\treturn",
		"}",
		"",
		"func (s *svc) second() {",
		"\tval := 1000",
		"\treturn",
		"}",
		"",
		"func formatted(items []string) {",
		"\tcall(",
		"\t\t\"alpha\",",
		"\t\t\"beta\",",
		"\t)",
		"}",
		"",
		"func fuzzyTarget() {",
		"\talpha := computeValue(10)",
		"\tbeta := transformValue(alpha)",
		"\tgamma := finalizeResult(beta)",
		"}",
	}, "\n")

	cases := []struct {
		name       string
		op         ParsedOp
		wantMethod MatchMethod
		wantScore  int
		wantScope  string
		wantCount  int
		wantSubstr string
	}{
		{
			name:       "empty_search",
			op:         ParsedOp{Kind: OpReplace, Find: "   "},
			wantMethod: MethodNone,
			wantScore:  0,
			wantCount:  0,
		},
		{
			name:       "exact_with_receiver_scope_hint",
			op:         ParsedOp{Kind: OpReplace, Find: "\tval := 1000\n\treturn", Replace: "\tval := 2000\n\treturn", ScopeHint: "svc.second"},
			wantMethod: MethodExact,
			wantScore:  100,
			wantScope:  "second",
			wantCount:  2,
			wantSubstr: "\tval := 2000",
		},
		{
			name:       "indent_adjusted",
			op:         ParsedOp{Kind: OpReplace, Find: "    val := 1000\n    return", Replace: "    val := 42\n    return"},
			wantMethod: MethodIndent,
			wantScore:  100,
			wantCount:  2,
			wantSubstr: "\tval := 42\n\treturn",
		},
		{
			name:       "token_format_quotes_multiline_trailing_comma",
			op:         ParsedOp{Kind: OpReplace, Find: "call('alpha', 'beta')", Replace: "call('x', 'y')"},
			wantMethod: MethodTokenFormat,
			wantScore:  96,
			wantScope:  "formatted",
			wantCount:  1,
			wantSubstr: "\tcall('x', 'y')",
		},
		{
			name:       "fuzzy_near_match",
			op:         ParsedOp{Kind: OpReplace, Find: "\talpha := computeValue(10)\n\tbeta := transformValue(alpha)\n\tgamma := finalize(beta)", Replace: "\treturn nil"},
			wantMethod: MethodFuzzy,
			wantCount:  1,
		},
		{
			name:       "no_match",
			op:         ParsedOp{Kind: OpReplace, Find: "completelyUnrelatedIdentifierXYZ()"},
			wantMethod: MethodNone,
			wantScore:  0,
			wantCount:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cands, score, method, _ := LocateMatches(fileSrc, tc.op)
			if method != tc.wantMethod || len(cands) != tc.wantCount {
				t.Fatalf("LocateMatches() = (len=%d, score=%d, method=%s), want (len=%d, method=%s)", len(cands), score, method, tc.wantCount, tc.wantMethod)
			}
			if tc.wantScore > 0 && score != tc.wantScore {
				t.Fatalf("score = %d, want %d", score, tc.wantScore)
			}
			if tc.wantScope != "" && cands[0].ScopeName != tc.wantScope {
				t.Fatalf("cands[0].ScopeName = %q, want %q", cands[0].ScopeName, tc.wantScope)
			}
			if tc.wantSubstr != "" && !strings.Contains(cands[0].ReplaceText, tc.wantSubstr) {
				t.Fatalf("ReplaceText = %q, want substr %q", cands[0].ReplaceText, tc.wantSubstr)
			}
		})
	}

	diff := BuildUnifiedDiff("a\nb", "a\nc\nd", 10)
	if len(diff) != 4 || diff[0].Type != DiffEqual || diff[1].Type != DiffDelete || diff[2].Type != DiffAdd || diff[3].OldLine != 0 {
		t.Fatalf("unexpected BuildUnifiedDiff result: %+v", diff)
	}
}

func TestResolveSafeProjectPathAndToken(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	root := paths.ResolveAbs(dir)

	tokA, err := GenerateSessionToken()
	tokB, err2 := GenerateSessionToken()
	if err != nil || err2 != nil || len(tokA) != 32 || tokA == tokB {
		t.Fatalf("unexpected session tokens: %q vs %q (%v, %v)", tokA, tokB, err, err2)
	}

	cases := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{"empty", "   ", true},
		{"parent_escape", "../secret.txt", true},
		{"dot_root", ".", true},
		{"dot_env", ".env", true},
		{"dot_env_prod", ".env.production", true},
		{"dot_retasign", ".retasign", true},
		{"go_sum", "go.sum", true},
		{"git_config", ".git/config", true},
		{"env_example_allowed", ".env.example", false},
		{"nested_new_file", "internal/sub/file.go", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := resolveSafeProjectPath(root, tc.raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("resolveSafeProjectPath(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
			}
		})
	}

	if runtime.GOOS != "windows" {
		outside := t.TempDir()
		linkPath := filepath.Join(root, "escape-link")
		if symErr := os.Symlink(outside, linkPath); symErr == nil {
			if _, _, err := resolveSafeProjectPath(root, "escape-link/pwn.txt"); err == nil {
				t.Fatal("expected symlink escaping root to be rejected")
			}
		}
	}
}

func TestAnalyzeApplyAndUndoLifecycle(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	root := paths.ResolveAbs(dir)

	appPath := testutil.WriteFile(t, filepath.Join(root, "app.go"), strings.Join([]string{
		"package main",
		"",
		"func first() int {",
		"\treturn 1",
		"}",
		"",
		"func second() int {",
		"\treturn 1",
		"}",
		"",
		"func third() int {",
		"\treturn 1",
		"}",
	}, "\n")+"\n")
	delPath := testutil.WriteFile(t, filepath.Join(root, "obsolete.txt"), "remove me\n")

	rawOps := []ParsedOp{
		{Index: 1, FilePath: "app.go", Kind: OpReplace, Find: "\treturn 1", Replace: "\treturn 2", ScopeHint: "second"},
		{Index: 2, FilePath: "app.go", Kind: OpInsertBefore, Find: "func third() int {", Replace: "// third comment"},
		{Index: 3, FilePath: "created/sub.txt", Kind: OpWriteFile, Replace: "hello new\n"},
		{Index: 4, FilePath: "obsolete.txt", Kind: OpDeleteFile},
		{Index: 5, FilePath: "missing.txt", Kind: OpDeleteFile},
		{Index: 6, FilePath: "app.go", Kind: OpReplace, Find: "missing", Replace: "x", HasElision: true},
		{Index: 7, FilePath: "../escape.txt", Kind: OpWriteFile, Replace: "bad"},
	}

	res, err := AnalyzeWorkspace(root, rawOps)
	if err != nil {
		t.Fatalf("AnalyzeWorkspace failed: %v", err)
	}
	if res.Summary.Total != 7 || res.Summary.Green != 2 || res.Summary.Yellow != 2 || res.Summary.Red != 3 {
		t.Fatalf("unexpected summary: %+v", res.Summary)
	}
	if !res.Operations[4].Blocked {
		t.Fatal("missing DeleteFile must be marked Blocked")
	}

	appliedIDs, err := ApplySelected(root, rawOps, map[string]int{
		"op-1": 0,
		"op-2": 0,
		"op-3": 0,
		"op-4": 0,
		"op-5": 0,
		"op-6": 0,
	})
	if err != nil {
		t.Fatalf("ApplySelected failed: %v", err)
	}
	if len(appliedIDs) != 4 {
		t.Fatalf("appliedIDs = %v, want 4 applied ops", appliedIDs)
	}

	gotApp := testutil.ReadFile(t, appPath)
	testutil.AssertContains(t, gotApp, "func second() int {\n\treturn 2\n}")
	testutil.AssertContains(t, gotApp, "// third comment\nfunc third() int {")
	testutil.AssertFileExists(t, filepath.Join(root, "created", "sub.txt"))
	testutil.AssertFileNotExists(t, delPath)

	restored, err := UndoLatest(root)
	if err != nil || restored != 3 {
		t.Fatalf("UndoLatest() = (%d, %v), want (3, nil)", restored, err)
	}
	testutil.AssertNotContains(t, testutil.ReadFile(t, appPath), "return 2")
	testutil.AssertFileNotExists(t, filepath.Join(root, "created", "sub.txt"))
	if gotDel := testutil.ReadFile(t, delPath); gotDel != "remove me\n" {
		t.Fatalf("restored obsolete.txt = %q", gotDel)
	}

	if _, err := UndoLatest(root); err == nil {
		t.Fatal("expected error when no undo history remains")
	}
}

func TestApplyRejectsOverlapAndReplaceAll(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	root := paths.ResolveAbs(dir)

	filePath := testutil.WriteFile(t, filepath.Join(root, "multi.txt"), "foo 1\nfoo 2\n")
	replaceAllOps := []ParsedOp{{Index: 1, FilePath: "multi.txt", Kind: OpReplaceAll, Find: "foo", Replace: "bar"}}
	ids, err := ApplySelected(root, replaceAllOps, map[string]int{"op-1": 0})
	if err != nil || len(ids) != 1 {
		t.Fatalf("OpReplaceAll failed: ids=%v err=%v", ids, err)
	}
	if got := testutil.ReadFile(t, filePath); got != "bar 1\nbar 2\n" {
		t.Fatalf("OpReplaceAll result = %q", got)
	}

	overlapOps := []ParsedOp{
		{Index: 1, FilePath: "multi.txt", Kind: OpReplace, Find: "bar 1\nbar 2", Replace: "x"},
		{Index: 2, FilePath: "multi.txt", Kind: OpReplace, Find: "bar 2", Replace: "y"},
	}
	if _, err := ApplySelected(root, overlapOps, map[string]int{"op-1": 0, "op-2": 0}); err == nil {
		t.Fatal("expected overlapping edits error")
	}

	mixedOps := []ParsedOp{
		{Index: 1, FilePath: "multi.txt", Kind: OpWriteFile, Replace: "fresh"},
		{Index: 2, FilePath: "multi.txt", Kind: OpReplace, Find: "bar 1", Replace: "z"},
	}
	if _, err := ApplySelected(root, mixedOps, map[string]int{"op-1": 0, "op-2": 0}); err == nil {
		t.Fatal("expected combining WriteFile and Replace on same file to fail")
	}
}

func TestServerHandlersAndTokenAuth(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	root := paths.ResolveAbs(dir)
	targetPath := testutil.WriteFile(t, filepath.Join(root, "demo.txt"), "alpha\nbeta\n")

	state := &serverState{
		Root:        root,
		Token:       "secret-token",
		ShutdownSig: make(chan struct{}),
	}

	unauthReq := httptest.NewRequest(http.MethodGet, "/?token=wrong", nil)
	unauthRec := httptest.NewRecorder()
	state.handleIndex(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthRec.Code)
	}

	idxReq := httptest.NewRequest(http.MethodGet, "/?token=secret-token", nil)
	idxRec := httptest.NewRecorder()
	state.handleIndex(idxRec, idxReq)
	if idxRec.Code != http.StatusOK || !strings.Contains(idxRec.Body.String(), "reta") {
		t.Fatalf("unexpected handleIndex response: code=%d", idxRec.Code)
	}

	md := "`demo.txt`\nFind:\n```text\nalpha\n```\nReplace:\n```text\nALPHA\n```"
	analyzeBody, _ := json.Marshal(map[string]string{"markdown": md})
	analyzeReq := httptest.NewRequest(http.MethodPost, "/api/analyze", bytes.NewReader(analyzeBody))
	analyzeReq.Header.Set("X-Reta-Token", "secret-token")
	analyzeRec := httptest.NewRecorder()
	state.handleAPIAnalyze(analyzeRec, analyzeReq)
	if analyzeRec.Code != http.StatusOK {
		t.Fatalf("handleAPIAnalyze code=%d body=%s", analyzeRec.Code, analyzeRec.Body.String())
	}

	getApplyReq := httptest.NewRequest(http.MethodGet, "/api/apply?token=secret-token", nil)
	getApplyRec := httptest.NewRecorder()
	state.handleAPIApply(getApplyRec, getApplyReq)
	if getApplyRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /api/apply, got %d", getApplyRec.Code)
	}

	applyBody := []byte(`{"selected":{"op-1":0}}`)
	applyReq := httptest.NewRequest(http.MethodPost, "/api/apply", bytes.NewReader(applyBody))
	applyReq.Header.Set("X-Reta-Token", "secret-token")
	applyRec := httptest.NewRecorder()
	state.handleAPIApply(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("handleAPIApply code=%d body=%s", applyRec.Code, applyRec.Body.String())
	}
	var applyResp struct {
		AppliedCount int      `json:"applied_count"`
		AppliedIDs   []string `json:"applied_ids"`
	}
	if err := json.Unmarshal(applyRec.Body.Bytes(), &applyResp); err != nil {
		t.Fatal(err)
	}
	if applyResp.AppliedCount != 1 || len(applyResp.AppliedIDs) != 1 || applyResp.AppliedIDs[0] != "op-1" {
		t.Fatalf("unexpected applyResp: %+v", applyResp)
	}
	testutil.AssertContains(t, testutil.ReadFile(t, targetPath), "ALPHA")

	undoReq := httptest.NewRequest(http.MethodPost, "/api/undo?token=secret-token", nil)
	undoRec := httptest.NewRecorder()
	state.handleAPIUndo(undoRec, undoReq)
	if undoRec.Code != http.StatusOK {
		t.Fatalf("handleAPIUndo code=%d body=%s", undoRec.Code, undoRec.Body.String())
	}
	testutil.AssertNotContains(t, testutil.ReadFile(t, targetPath), "ALPHA")

	closeReq := httptest.NewRequest(http.MethodPost, "/api/close?token=secret-token", nil)
	closeRec := httptest.NewRecorder()
	state.handleAPIClose(closeRec, closeReq)
	if closeRec.Code != http.StatusOK {
		t.Fatalf("handleAPIClose code=%d", closeRec.Code)
	}
	select {
	case <-state.ShutdownSig:
	case <-time.After(2 * time.Second):
		t.Fatal("ShutdownSig was not closed after /api/close")
	}
}

func TestRunCLIValidationAndUndo(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	testutil.SilenceStdio(t)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_flag", []string{"--unknown"}, 2},
		{"undo_with_file", []string{"--undo", "patch.md"}, 2},
		{"undo_with_stdin", []string{"--undo", "--stdin"}, 2},
		{"stdin_with_file", []string{"--stdin", "patch.md"}, 2},
		{"unsigned_project", []string{"--undo"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.AssertExitCode(t, Run(tc.args), tc.code)
		})
	}

	if _, err := retasign.WriteSignature(dir); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{"--undo"}), 1)
	testutil.AssertExitCode(t, Run([]string{"missing.md"}), 1)
	testutil.AssertExitCode(t, Run([]string{"a.md", "b.md"}), 2)

	root := paths.ResolveAbs(dir)
	target := testutil.WriteFile(t, filepath.Join(root, "x.txt"), "before\n")
	if _, err := ApplySelected(root, []ParsedOp{{Index: 1, FilePath: "x.txt", Kind: OpReplace, Find: "before", Replace: "after"}}, map[string]int{"op-1": 0}); err != nil {
		t.Fatal(err)
	}
	testutil.AssertExitCode(t, Run([]string{"--undo"}), 0)
	if got := testutil.ReadFile(t, target); got != "before\n" {
		t.Fatalf("x.txt after --undo = %q, want before\\n", got)
	}

	if gotEditor := config.Editor(); gotEditor != config.DefaultEditor {
		t.Fatalf("default Editor() = %q, want %q", gotEditor, config.DefaultEditor)
	}
}

func TestParseMarkdownExtendedFormats(t *testing.T) {
	cases := []struct {
		name string
		md   string
		want []ParsedOp
	}{
		{
			name: "bare_search_replace_outside_fence",
			md: strings.Join([]string{
				"File: bare.go",
				"<<<<<<< SEARCH",
				"old()",
				"=======",
				"new()",
				">>>>>>> REPLACE",
			}, "\n"),
			want: []ParsedOp{{
				Index:    1,
				FilePath: "bare.go",
				Language: "go",
				Kind:     OpReplace,
				Find:     "old()",
				Replace:  "new()",
			}},
		},
		{
			name: "unclosed_fence_full_file",
			md:   "File: note.txt\nFull File:\n```text\nline1",
			want: []ParsedOp{{
				Index:    1,
				FilePath: "note.txt",
				Language: "text",
				Kind:     OpWriteFile,
				Replace:  "line1",
			}},
		},
		{
			name: "empty_replace_becomes_delete_and_replace_all_insert_before",
			md: strings.Join([]string{
				"File: app.go",
				"Find:",
				"```go",
				"dead()",
				"```",
				"Replace:",
				"```go",
				"```",
				"Replace All:",
				"```go",
				"foo",
				"```",
				"With:",
				"```go",
				"bar",
				"```",
				"Insert Before:",
				"```go",
				"func main()",
				"```",
				"With:",
				"```go",
				"// entry",
				"```",
			}, "\n"),
			want: []ParsedOp{
				{Index: 1, FilePath: "app.go", Language: "go", Kind: OpDelete, Find: "dead()"},
				{Index: 2, FilePath: "app.go", Language: "go", Kind: OpReplaceAll, Find: "foo", Replace: "bar"},
				{Index: 3, FilePath: "app.go", Language: "go", Kind: OpInsertBefore, Find: "func main()", Replace: "// entry"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseMarkdown(tc.md)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseMarkdown() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestApplyInsertAfterDeleteOverwriteAndMissingFile(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	root := paths.ResolveAbs(dir)

	srcPath := testutil.WriteFile(t, filepath.Join(root, "src.txt"), "alpha\nremove_me\nomega\n")
	overwritePath := testutil.WriteFile(t, filepath.Join(root, "overwrite.txt"), "old-content\n")

	ops := []ParsedOp{
		{Index: 1, FilePath: "src.txt", Kind: OpInsertAfter, Find: "alpha", Replace: "inserted"},
		{Index: 2, FilePath: "src.txt", Kind: OpDelete, Find: "remove_me"},
		{Index: 3, FilePath: "overwrite.txt", Kind: OpWriteFile, Replace: "new-content\n"},
		{Index: 4, FilePath: "missing.txt", Kind: OpReplace, Find: "x", Replace: "y"},
	}

	res, err := AnalyzeWorkspace(root, ops)
	if err != nil {
		t.Fatalf("AnalyzeWorkspace failed: %v", err)
	}
	if res.Operations[2].Method != MethodFullFile || res.Operations[2].Tier != TierYellow {
		t.Fatalf("expected overwrite OpWriteFile to be MethodFullFile/TierYellow, got %+v", res.Operations[2])
	}
	if !res.Operations[3].Blocked || res.Operations[3].Tier != TierRed {
		t.Fatalf("expected missing target file to be blocked TierRed, got %+v", res.Operations[3])
	}

	applied, err := ApplySelected(root, ops, map[string]int{"op-1": 0, "op-2": 0, "op-3": 0, "op-4": 0})
	if err != nil || len(applied) != 3 {
		t.Fatalf("ApplySelected() = (%v, %v), want 3 applied ops", applied, err)
	}
	if got := testutil.ReadFile(t, srcPath); got != "alpha\ninserted\n\nomega\n" {
		t.Fatalf("src.txt = %q", got)
	}
	if got := testutil.ReadFile(t, overwritePath); got != "new-content\n" {
		t.Fatalf("overwrite.txt = %q", got)
	}

	restored, err := UndoLatest(root)
	if err != nil || restored != 2 {
		t.Fatalf("UndoLatest() = (%d, %v), want (2, nil)", restored, err)
	}
	if got := testutil.ReadFile(t, overwritePath); got != "old-content\n" {
		t.Fatalf("overwrite.txt after undo = %q", got)
	}
}

func TestServerAdditionalEndpointsAndErrors(t *testing.T) {
	dir := testutil.EnterTempDir(t)
	root := paths.ResolveAbs(dir)
	testutil.WriteFile(t, filepath.Join(root, "demo.txt"), "hello\n")

	state := &serverState{
		Root:        root,
		Token:       "tok123",
		Markdown:    "`demo.txt`\nFind:\n```text\nhello\n```\nReplace:\n```text\nworld\n```",
		ShutdownSig: make(chan struct{}),
	}

	cssRec := httptest.NewRecorder()
	handleStaticAsset("web/styles.css", "text/css; charset=utf-8")(cssRec, httptest.NewRequest(http.MethodGet, "/styles.css", nil))
	if cssRec.Code != http.StatusOK || !strings.Contains(cssRec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("styles.css GET = %d (%s)", cssRec.Code, cssRec.Header().Get("Content-Type"))
	}

	cssPostRec := httptest.NewRecorder()
	handleStaticAsset("web/styles.css", "text/css")(cssPostRec, httptest.NewRequest(http.MethodPost, "/styles.css", nil))
	if cssPostRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("styles.css POST = %d, want 405", cssPostRec.Code)
	}

	missAssetRec := httptest.NewRecorder()
	handleStaticAsset("web/missing.css", "text/css")(missAssetRec, httptest.NewRequest(http.MethodGet, "/missing.css", nil))
	if missAssetRec.Code != http.StatusNotFound {
		t.Fatalf("missing asset = %d, want 404", missAssetRec.Code)
	}

	notFoundIdx := httptest.NewRecorder()
	state.handleIndex(notFoundIdx, httptest.NewRequest(http.MethodGet, "/other?token=tok123", nil))
	if notFoundIdx.Code != http.StatusNotFound {
		t.Fatalf("handleIndex(/other) = %d, want 404", notFoundIdx.Code)
	}

	getAnalyzeRec := httptest.NewRecorder()
	state.handleAPIAnalyze(getAnalyzeRec, httptest.NewRequest(http.MethodGet, "/api/analyze?token=tok123", nil))
	if getAnalyzeRec.Code != http.StatusOK || len(state.RawOps) != 1 {
		t.Fatalf("GET /api/analyze = %d, RawOps=%d", getAnalyzeRec.Code, len(state.RawOps))
	}

	badAnalyzeRec := httptest.NewRecorder()
	state.handleAPIAnalyze(badAnalyzeRec, httptest.NewRequest(http.MethodPost, "/api/analyze?token=tok123", strings.NewReader("{bad")))
	if badAnalyzeRec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid JSON /api/analyze = %d, want 400", badAnalyzeRec.Code)
	}

	badApplyRec := httptest.NewRecorder()
	state.handleAPIApply(badApplyRec, httptest.NewRequest(http.MethodPost, "/api/apply?token=tok123", strings.NewReader("{bad")))
	if badApplyRec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid JSON /api/apply = %d, want 400", badApplyRec.Code)
	}

	noUndoRec := httptest.NewRecorder()
	state.handleAPIUndo(noUndoRec, httptest.NewRequest(http.MethodPost, "/api/undo?token=tok123", nil))
	if noUndoRec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/undo without history = %d, want 400", noUndoRec.Code)
	}

	clipUnauthRec := httptest.NewRecorder()
	state.handleAPIClipboard(clipUnauthRec, httptest.NewRequest(http.MethodGet, "/api/clipboard", nil))
	if clipUnauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/clipboard unauth = %d, want 401", clipUnauthRec.Code)
	}

	openEscapeRec := httptest.NewRecorder()
	state.handleAPIOpen(openEscapeRec, httptest.NewRequest(http.MethodPost, "/api/open?token=tok123", strings.NewReader(`{"path":"../escape.txt","line":1}`)))
	if openEscapeRec.Code != http.StatusInternalServerError {
		t.Fatalf("POST /api/open escape = %d, want 500", openEscapeRec.Code)
	}

	openMissingRec := httptest.NewRecorder()
	state.handleAPIOpen(openMissingRec, httptest.NewRequest(http.MethodPost, "/api/open?token=tok123", strings.NewReader(`{"path":"missing.txt","line":2}`)))
	if openMissingRec.Code != http.StatusOK || !strings.Contains(openMissingRec.Body.String(), "does not exist") {
		t.Fatalf("POST /api/open missing = %d body=%s", openMissingRec.Code, openMissingRec.Body.String())
	}

	closeGetRec := httptest.NewRecorder()
	state.handleAPIClose(closeGetRec, httptest.NewRequest(http.MethodGet, "/api/close?token=tok123", nil))
	if closeGetRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/close = %d, want 405", closeGetRec.Code)
	}
}
