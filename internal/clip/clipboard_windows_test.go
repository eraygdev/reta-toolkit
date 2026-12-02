//go:build windows

package clip

import (
	"encoding/binary"
	"testing"

	"golang.org/x/sys/windows"
)

func TestBuildDropFilesPayload(t *testing.T) {
	paths := []string{`C:\tmp\a.md`, `C:\tmp\b dir\c.md`}
	payload, err := buildDropFilesPayload(paths)
	if err != nil {
		t.Fatalf("buildDropFilesPayload failed: %v", err)
	}
	if len(payload) < 24 {
		t.Fatalf("payload too short: %d", len(payload))
	}
	if offset := binary.LittleEndian.Uint32(payload[0:4]); offset != 20 {
		t.Fatalf("DROPFILES pFiles = %d, want 20", offset)
	}
	if wide := binary.LittleEndian.Uint32(payload[16:20]); wide != 1 {
		t.Fatalf("DROPFILES fWide = %d, want 1", wide)
	}

	body := payload[20:]
	if len(body)%2 != 0 {
		t.Fatalf("expected even UTF-16 byte length, got %d", len(body))
	}
	units := make([]uint16, len(body)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(body[i*2:])
	}
	if units[len(units)-1] != 0 || units[len(units)-2] != 0 {
		t.Fatalf("expected double-NUL terminator, got %v", units[len(units)-2:])
	}
	if first := windows.UTF16ToString(units); first != paths[0] {
		t.Fatalf("first decoded path = %q, want %q", first, paths[0])
	}
}
