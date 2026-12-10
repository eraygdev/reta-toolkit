//go:build windows

package clean

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
	"golang.org/x/sys/windows"
)

const windowsChromeCloseDelay = 1 * time.Second

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

func windowsDiskStats(path string) (usedGB, availGB float64, availKB, totalKB uint64, pctUsed float64) {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	var freeBytes, totalBytes, availBytes uint64
	if err := windows.GetDiskFreeSpaceEx(p16, &freeBytes, &totalBytes, &availBytes); err != nil || totalBytes == 0 {
		return
	}
	usedBytes := totalBytes - availBytes
	totalKB = totalBytes / fsutil.BytesPerKB
	availKB = freeBytes / fsutil.BytesPerKB
	usedGB = float64(usedBytes) / fsutil.BytesPerGB
	availGB = float64(freeBytes) / fsutil.BytesPerGB
	pctUsed = (float64(usedBytes) / float64(totalBytes)) * 100
	return
}

func windowsMemStats() (usedMB, availMB int64) {
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	proc := k32.NewProc("GlobalMemoryStatusEx")
	if err := proc.Find(); err != nil {
		return 0, 0
	}
	var ms memoryStatusEx
	ms.dwLength = uint32(unsafe.Sizeof(ms))
	ret, _, _ := syscall.SyscallN(proc.Addr(), uintptr(unsafe.Pointer(&ms)))
	if ret == 0 {
		return 0, 0
	}
	availMB = int64(ms.ullAvailPhys / fsutil.BytesPerMB)
	usedMB = int64((ms.ullTotalPhys - ms.ullAvailPhys) / fsutil.BytesPerMB)
	return usedMB, availMB
}

func cleanWindowsChromeCache(localAppData string) {
	c := ui.Colors()
	fmt.Printf("  %s── Google Chrome Cache ──%s\n", c.Yellow, c.Reset)
	ui.PrintDim(os.Stdout, "Note: Running Chrome instances will be terminated.")
	if !ui.ConfirmYes(os.Stdout, "  Clean Google Chrome cache? [y/N] ") || localAppData == "" {
		fmt.Println("")
		ui.PrintDim(os.Stdout, "Chrome cache cleanup skipped.")
		return
	}
	fmt.Println("")
	if out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq chrome.exe", "/FO", "CSV", "/NH").Output(); err == nil && strings.Contains(strings.ToLower(string(out)), "chrome.exe") {
		if killErr := exec.Command("taskkill", "/F", "/IM", "chrome.exe").Run(); killErr != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("terminating Chrome: %v", killErr))
		}
		time.Sleep(windowsChromeCloseDelay)
	}
	chromeData := filepath.Join(localAppData, "Google", "Chrome", "User Data")
	profiles, globErr := filepath.Glob(filepath.Join(chromeData, "Profile *"))
	if globErr != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("listing Chrome profiles: %v", globErr))
	}
	profiles = append([]string{filepath.Join(chromeData, "Default")}, profiles...)
	for _, prof := range profiles {
		if info, err := os.Stat(prof); err == nil && info.IsDir() {
			warnCleanupErr(removeDirContents(filepath.Join(prof, "Cache")))
			warnCleanupErr(removeDirContents(filepath.Join(prof, "Code Cache")))
			warnCleanupErr(removeDirContents(filepath.Join(prof, "GPUCache")))
		}
	}
	ui.StatusOK(os.Stdout, "Chrome cache cleared")
}

func runPlatformClean() error {
	c := ui.Colors()
	home, err := paths.HomeDir()
	if err != nil {
		return cli.Wrap(1, err, "resolving home directory")
	}
	if home == "" {
		return cli.Exit(1, "home directory path is empty")
	}
	localAppData := os.Getenv("LOCALAPPDATA")
	fmt.Println("reta clean")
	fmt.Println("")

	usedBefore, availBefore, beforeAvailKB, totalKB, pctBefore := windowsDiskStats(home)
	memUsedBefore, memAvailBefore := windowsMemStats()

	fmt.Printf("  %sBefore Cleanup:%s\n", c.Bold, c.Reset)
	fmt.Printf("    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", usedBefore, availBefore, pctBefore)
	fmt.Printf("    RAM:          Used: %dMi / Available: %dMi\n", memUsedBefore, memAvailBefore)
	fmt.Println("")

	fmt.Printf("  %s── Safe Cleanup ──%s\n", c.Yellow, c.Reset)

	fmt.Println("  [1/4] Purging pip cache...")
	pipLocal := ""
	if localAppData != "" {
		pipLocal = filepath.Join(localAppData, "pip", "cache")
	}
	warnCleanupErr(purgePipCache(pipLocal, filepath.Join(home, ".cache", "pip")))
	ui.StatusOK(os.Stdout, "pip cache cleared")

	fmt.Println("  [2/4] Removing Python cache files...")
	warnCleanupErr(cleanPythonCaches(home))
	ui.StatusOK(os.Stdout, "Python caches removed")

	fmt.Println("  [3/4] Cleaning temporary files...")
	if tmpDir := os.TempDir(); tmpDir != "" {
		warnCleanupErr(removeDirContents(tmpDir))
	}
	ui.StatusOK(os.Stdout, "Temp folder cleaned")

	fmt.Println("  [4/4] Cleaning developer caches...")
	warnCleanupErr(removeCachePath(filepath.Join(home, ".cache", "pre-commit")))
	if localAppData != "" {
		warnCleanupErr(removeCachePath(filepath.Join(localAppData, "go-build")))
	}
	ui.StatusOK(os.Stdout, "Developer caches cleared")
	fmt.Println("")

	cleanWindowsChromeCache(localAppData)
	fmt.Println("")

	usedAfter, availAfter, afterAvailKB, _, pctAfter := windowsDiskStats(home)
	memUsedAfter, memAvailAfter := windowsMemStats()
	freedKB := int64(afterAvailKB) - int64(beforeAvailKB)

	fmt.Printf("  %sAfter Cleanup:%s\n", c.Bold, c.Reset)
	fmt.Printf("    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", usedAfter, availAfter, pctAfter)
	fmt.Printf("    RAM:          Used: %dMi / Available: %dMi (Delta: %+d Mi)\n", memUsedAfter, memAvailAfter, memAvailAfter-memAvailBefore)
	fmt.Println("")
	if freedKB > 0 && totalKB > 0 {
		pct := (float64(freedKB) / float64(totalKB)) * percentMultiplier
		fmt.Printf("    • Disk Space Freed : %s%.1f MB%s (%.2f%%)\n\n", c.Green, float64(freedKB)/kbPerMB, c.Reset, pct)
	} else {
		fmt.Print("    • Disk Space Freed : 0 B (No net change)\n\n")
	}

	ui.StatusOK(os.Stdout, "System cleanup completed.")
	ui.NextSteps([]string{"reta doctor      Verify system health"})
	return nil
}
