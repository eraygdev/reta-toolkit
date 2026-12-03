//go:build darwin

package apply

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const darwinScreensScript = `
ObjC.import("AppKit");
var screens = $.NSScreen.screens;
var count = screens.count;
var pH = count > 0 ? screens.objectAtIndex(0).frame.size.height : 0;
var out = [];
for (var i = 0; i < count; i++) {
	var s = screens.objectAtIndex(i);
	var vf = s.visibleFrame;
	out.push({
		x: Math.round(vf.origin.x),
		y: Math.round(pH - (vf.origin.y + vf.size.height)),
		width: Math.round(vf.size.width),
		height: Math.round(vf.size.height),
		is_primary: i === 0
	});
}
JSON.stringify(out);
`

func detectMonitorWorkAreas() ([]monitorRect, bool) {
	osaBin, err := exec.LookPath("osascript")
	if err != nil {
		return nil, false
	}
	out, err := exec.Command(osaBin, "-l", "JavaScript", "-e", darwinScreensScript).Output()
	if err != nil {
		return nil, false
	}
	var monitors []monitorRect
	if err := json.Unmarshal(out, &monitors); err != nil {
		return nil, false
	}
	return monitors, len(monitors) > 0
}

func findOpenTerminalDirs() []string {
	lsofBin, err := exec.LookPath("lsof")
	if err != nil {
		return nil
	}
	uid := strconv.Itoa(os.Getuid())
	out, _ := exec.Command(
		lsofBin, "-a", "-u", uid, "-d", "cwd", "-Fn",
		"-c", "bash", "-c", "zsh", "-c", "fish", "-c", "sh", "-c", "pwsh", "-c", "nu",
	).Output()

	seen := make(map[string]bool)
	var dirs []string
	for _, raw := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(raw, "n") || len(raw) < 2 {
			continue
		}
		dir := strings.TrimSpace(raw[1:])
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	return dirs
}

func watchClipboardEvents(ctx context.Context, onEvent func()) error {
	ticker := time.NewTicker(clipboardPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			onEvent()
		}
	}
}
