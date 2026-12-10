//go:build windows

package clip

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfUnicodeText           = 13
	cfHDrop                 = 15
	gmemMoveable            = 0x0002
	maxClipboardRetries     = 5
	clipboardRetryDelay     = 20 * time.Millisecond
	dropFilesHeaderSize     = 20
	dropFilesWideFlagOffset = 16
	estimatedPathBytes      = 64
	maxClipboardReadBytes   = 32 * 1024 * 1024
)

var (
	user32DLL        = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL      = windows.NewLazySystemDLL("kernel32.dll")
	procOpenClip     = user32DLL.NewProc("OpenClipboard")
	procCloseClip    = user32DLL.NewProc("CloseClipboard")
	procEmptyClip    = user32DLL.NewProc("EmptyClipboard")
	procGetClipData  = user32DLL.NewProc("GetClipboardData")
	procSetClipData  = user32DLL.NewProc("SetClipboardData")
	procGlobalAlloc  = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalFree   = kernel32DLL.NewProc("GlobalFree")
	procGlobalSize   = kernel32DLL.NewProc("GlobalSize")
	procMoveMemory   = kernel32DLL.NewProc("RtlMoveMemory")
)

// ClipboardTool reports Windows clipboard support.
func ClipboardTool() (string, bool) {
	return "Windows clipboard API", true
}

func openClipboardWithRetry() error {
	var openErr error
	for attempt := 0; attempt < maxClipboardRetries; attempt++ {
		ret, _, callErr := procOpenClip.Call(0)
		if ret != 0 {
			return nil
		}
		openErr = callErr
		time.Sleep(clipboardRetryDelay)
	}
	return fmt.Errorf("OpenClipboard failed: %w", openErr)
}

func writeClipboardBytes(format uintptr, payload []byte) error {
	if len(payload) == 0 {
		return fmt.Errorf("clipboard payload is empty")
	}
	byteLen := uintptr(len(payload))
	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClip.Call()

	if ret, _, emptyErr := procEmptyClip.Call(); ret == 0 {
		return fmt.Errorf("EmptyClipboard failed: %w", emptyErr)
	}

	hMem, _, allocErr := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc failed: %w", allocErr)
	}

	memPtr, _, lockErr := procGlobalLock.Call(hMem)
	if memPtr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock failed: %w", lockErr)
	}

	if err := procMoveMemory.Find(); err != nil {
		_, _, _ = procGlobalUnlock.Call(hMem)
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("RtlMoveMemory unavailable: %w", err)
	}
	// Resolve proc before pointer conversion.
	_, _, _ = syscall.SyscallN(procMoveMemory.Addr(), memPtr, uintptr(unsafe.Pointer(&payload[0])), byteLen)
	runtime.KeepAlive(payload)
	_, _, _ = procGlobalUnlock.Call(hMem)

	if ret, _, setErr := procSetClipData.Call(format, hMem); ret == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData failed: %w", setErr)
	}
	return nil
}

func readSystemClipboard() (string, error) {
	if err := openClipboardWithRetry(); err != nil {
		return "", err
	}
	defer procCloseClip.Call()

	hMem, _, _ := procGetClipData.Call(cfUnicodeText)
	if hMem == 0 {
		return "", nil
	}
	sizeBytes, _, sizeErr := procGlobalSize.Call(hMem)
	if sizeBytes == 0 {
		return "", fmt.Errorf("GlobalSize failed: %w", sizeErr)
	}
	readBytes := sizeBytes
	if readBytes > maxClipboardReadBytes {
		readBytes = maxClipboardReadBytes
	}
	if readBytes < 2 {
		return "", nil
	}
	ptr, _, lockErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return "", fmt.Errorf("GlobalLock failed: %w", lockErr)
	}
	defer procGlobalUnlock.Call(hMem)

	if err := procMoveMemory.Find(); err != nil {
		return "", fmt.Errorf("RtlMoveMemory unavailable: %w", err)
	}
	buf := make([]byte, readBytes)
	_, _, _ = syscall.SyscallN(procMoveMemory.Addr(), uintptr(unsafe.Pointer(&buf[0])), ptr, readBytes)
	runtime.KeepAlive(buf)

	u16 := make([]uint16, 0, len(buf)/2)
	for i := 0; i+1 < len(buf); i += 2 {
		val := binary.LittleEndian.Uint16(buf[i : i+2])
		if val == 0 {
			break
		}
		u16 = append(u16, val)
	}
	return windows.UTF16ToString(u16), nil
}

func writeSystemClipboard(text string) error {
	utf16, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("encoding UTF-16 text: %w", err)
	}
	payload := make([]byte, len(utf16)*2)
	for i, unit := range utf16 {
		binary.LittleEndian.PutUint16(payload[i*2:], unit)
	}
	return writeClipboardBytes(cfUnicodeText, payload)
}

func buildDropFilesPayload(absPaths []string) ([]byte, error) {
	var hdr [dropFilesHeaderSize]byte
	binary.LittleEndian.PutUint32(hdr[0:4], dropFilesHeaderSize)
	binary.LittleEndian.PutUint32(hdr[dropFilesWideFlagOffset:dropFilesHeaderSize], 1)
	buf := make([]byte, 0, len(hdr)+len(absPaths)*estimatedPathBytes)
	buf = append(buf, hdr[:]...)

	for _, p := range absPaths {
		u16, err := windows.UTF16FromString(p)
		if err != nil {
			return nil, fmt.Errorf("encoding UTF-16 path %s: %w", p, err)
		}
		for _, unit := range u16 {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], unit)
			buf = append(buf, b[:]...)
		}
	}
	buf = append(buf, 0, 0)
	return buf, nil
}

func writeSystemClipboardFiles(absPaths []string) error {
	if len(absPaths) == 0 {
		return fmt.Errorf("no files provided for clipboard")
	}
	payload, err := buildDropFilesPayload(absPaths)
	if err != nil {
		return err
	}
	return writeClipboardBytes(cfHDrop, payload)
}
