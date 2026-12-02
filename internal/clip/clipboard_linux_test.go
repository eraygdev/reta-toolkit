//go:build linux

package clip

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func createFakeBin(t *testing.T, dir, name string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestFormatFileURIList(t *testing.T) {
	got := formatFileURIList([]string{"/tmp/project_export.md", "/tmp/my dir/a file.md"})
	want := "file:///tmp/project_export.md\r\nfile:///tmp/my%20dir/a%20file.md\r\n"
	if got != want {
		t.Fatalf("formatFileURIList() = %q, want %q", got, want)
	}
}

func TestLookupAndDetectClipboardCommands(t *testing.T) {
	binDir := t.TempDir()
	createFakeBin(t, binDir, "wl-copy")
	createFakeBin(t, binDir, "xclip")

	cases := []struct {
		name     string
		pathEnv  string
		wayland  string
		display  string
		wantText string
		wantFile string
		wantOK   bool
	}{
		{"wayland_prefers_wl_copy", binDir, "wayland-0", ":0", "wl-copy", "wl-copy", true},
		{"x11_prefers_xclip", binDir, "", ":0", "xclip", "xclip", true},
		{"no_display_falls_back_to_xclip", binDir, "", "", "xclip", "xclip", true},
		{"no_tools_on_path", t.TempDir(), "wayland-0", ":0", "", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", tc.pathEnv)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			t.Setenv("DISPLAY", tc.display)

			gotBin, ok := ClipboardTool()
			if ok != tc.wantOK || gotBin != tc.wantText {
				t.Fatalf("ClipboardTool() = (%q, %v), want (%q, %v)", gotBin, ok, tc.wantText, tc.wantOK)
			}

			fileBin, fileArgs, err := detectFileClipboardCommand()
			if tc.wantOK {
				if err != nil || fileBin != tc.wantFile {
					t.Fatalf("detectFileClipboardCommand() = (%q, %v, %v), want bin=%q", fileBin, fileArgs, err, tc.wantFile)
				}
			} else if err == nil {
				t.Fatal("expected error when no clipboard binary is on PATH")
			}
		})
	}

	emptyDir := t.TempDir()
	createFakeBin(t, emptyDir, "xsel")
	t.Setenv("PATH", emptyDir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":0")
	bin, args, ok := detectClipboardCommand()
	if !ok || bin != "xsel" || !reflect.DeepEqual(args, []string{"--clipboard", "--input"}) {
		t.Fatalf("detectClipboardCommand(xsel) = (%q, %v, %v)", bin, args, ok)
	}
}
