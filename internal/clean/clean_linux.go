//go:build linux

package clean

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const minSnapListFields = 6

type linuxSnapshot struct {
	rootUsedGB  float64
	rootAvailGB float64
	rootAvailKB uint64
	rootTotalKB uint64
	rootPctUsed float64
	homeUsedGB  float64
	homeAvailGB float64
	homeAvailKB uint64
	homeTotalKB uint64
	homePctUsed float64
	memUsedMB   int64
	memFreeMB   int64
	memAvailMB  int64
}

func sameDevice(a, b string) bool {
	var sa, sb syscall.Stat_t
	if syscall.Stat(a, &sa) != nil || syscall.Stat(b, &sb) != nil {
		return true
	}
	return sa.Dev == sb.Dev
}

func linuxMemStats() (usedMB, freeMB, availMB, swapUsedMB int64) {
	memBytes, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	vals := make(map[string]int64)
	for _, line := range strings.Split(string(memBytes), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			key := strings.TrimSuffix(fields[0], ":")
			if n, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				vals[key] = n
			}
		}
	}
	totalKB := vals["MemTotal"]
	freeKB := vals["MemFree"]
	availKB := vals["MemAvailable"]
	swapTotal := vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	usedMB = (totalKB - availKB) / kbPerMB
	freeMB = freeKB / kbPerMB
	availMB = availKB / kbPerMB
	swapUsedMB = (swapTotal - swapFree) / kbPerMB
	return
}

func captureLinuxSnapshot(home string, isSameFS bool) linuxSnapshot {
	var snap linuxSnapshot
	snap.rootUsedGB, snap.rootAvailGB, snap.rootAvailKB, snap.rootTotalKB, snap.rootPctUsed = unixDiskStats("/")
	if !isSameFS {
		snap.homeUsedGB, snap.homeAvailGB, snap.homeAvailKB, snap.homeTotalKB, snap.homePctUsed = unixDiskStats(home)
	}
	snap.memUsedMB, snap.memFreeMB, snap.memAvailMB, _ = linuxMemStats()
	return snap
}

func printLinuxSnapshot(title string, snap linuxSnapshot, isSameFS bool) {
	c := ui.Colors()
	fmt.Printf("  %s%s%s\n", c.Bold, title, c.Reset)
	fmt.Printf("    Disk (/):     Used: %.1fG / Free: %.1fG (%.0f%% used)\n", snap.rootUsedGB, snap.rootAvailGB, snap.rootPctUsed)
	if !isSameFS {
		fmt.Printf("    Disk (HOME):  Used: %.1fG / Free: %.1fG (%.0f%% used)\n", snap.homeUsedGB, snap.homeAvailGB, snap.homePctUsed)
	}
	fmt.Printf("    RAM:          Used: %dMi / Free: %dMi (Available: %dMi)\n", snap.memUsedMB, snap.memFreeMB, snap.memAvailMB)
	fmt.Println("")
}

func acquireSudoAccess() bool {
	ui.PrintDim(os.Stdout, "Requesting administrative privileges...")
	sudoCmd := exec.Command("sudo", "-v")
	sudoCmd.Stdin = os.Stdin
	sudoCmd.Stdout = os.Stdout
	sudoCmd.Stderr = os.Stderr
	if sudoCmd.Run() == nil {
		return true
	}
	ui.StatusWarn(os.Stdout, "Sudo access unavailable; skipping system-level cleanup steps.")
	return false
}

func cleanAptCache(hasSudo bool) {
	if !hasSudo {
		ui.PrintDim(os.Stdout, "apt cleanup skipped.")
		return
	}
	if _, err := exec.LookPath("apt-get"); err != nil {
		ui.PrintDim(os.Stdout, "apt cleanup skipped.")
		return
	}
	if err := exec.Command("sudo", "apt-get", "clean").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("apt-get clean failed: %v", err))
	}
	if err := exec.Command("sudo", "apt-get", "autoclean").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("apt-get autoclean failed: %v", err))
	}
	ui.StatusOK(os.Stdout, "apt cache cleaned")
	if !ui.ConfirmYes(os.Stdout, "    Remove unused apt dependencies (autoremove)? [y/N] ") {
		ui.PrintDim(os.Stdout, "apt autoremove skipped.")
		return
	}
	if err := exec.Command("sudo", "apt-get", "autoremove", "-y").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("apt-get autoremove failed: %v", err))
		return
	}
	ui.StatusOK(os.Stdout, "Unused apt packages removed")
}

func cleanTrashDir(trashDir string) {
	entries, err := os.ReadDir(trashDir)
	if err != nil || len(entries) == 0 {
		ui.PrintDim(os.Stdout, "Trash is already empty.")
		return
	}
	if !ui.ConfirmYes(os.Stdout, "    Empty user trash bin permanently? [y/N] ") {
		ui.PrintDim(os.Stdout, "Trash cleanup skipped.")
		return
	}
	warnCleanupErr(removeDirContents(trashDir))
	ui.StatusOK(os.Stdout, "Trash emptied")
}

func vacuumJournalLogs(hasSudo bool) {
	if !hasSudo {
		ui.PrintDim(os.Stdout, "Journal cleanup skipped.")
		return
	}
	if _, err := exec.LookPath("journalctl"); err != nil {
		ui.PrintDim(os.Stdout, "Journal cleanup skipped.")
		return
	}
	if err := exec.Command("sudo", "journalctl", "--vacuum-time=3d").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("journalctl vacuum failed: %v", err))
		return
	}
	ui.StatusOK(os.Stdout, "Journal logs trimmed")
}

func cleanDisabledSnaps(hasSudo bool) {
	if !hasSudo {
		ui.PrintDim(os.Stdout, "Snap cleanup skipped.")
		return
	}
	if _, err := exec.LookPath("snap"); err != nil {
		ui.PrintDim(os.Stdout, "Snap cleanup skipped.")
		return
	}
	out, err := exec.Command("snap", "list", "--all").Output()
	if err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("listing snaps failed: %v", err))
		return
	}
	hasErr := false
	for i, line := range strings.Split(string(out), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < minSnapListFields {
			continue
		}
		notes := fields[len(fields)-1]
		isDisabled := false
		for _, tag := range strings.Split(notes, ",") {
			if tag == "disabled" {
				isDisabled = true
				break
			}
		}
		if !isDisabled {
			continue
		}
		if rmErr := exec.Command("sudo", "snap", "remove", fields[0], "--revision="+fields[2]).Run(); rmErr != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("removing snap %s rev %s: %v", fields[0], fields[2], rmErr))
			hasErr = true
		}
	}
	if !hasErr {
		ui.StatusOK(os.Stdout, "Old snap revisions removed")
	}
}

func runHeavyLinuxCleanup(hasSudo bool) {
	if !hasSudo {
		return
	}
	c := ui.Colors()
	fmt.Printf("  %s── Heavy Operations (Optional) ──%s\n", c.Yellow, c.Reset)
	ui.PrintDim(os.Stdout, "Actions: Drop kernel page cache, Reset swap space")
	if !ui.ConfirmYes(os.Stdout, "  Perform heavy operations? [y/N] ") {
		fmt.Println("")
		ui.PrintDim(os.Stdout, "Heavy operations skipped.")
		fmt.Println("")
		return
	}

	fmt.Println("")
	fmt.Println("  Dropping kernel page cache...")
	if err := exec.Command("sudo", "sh", "-c", "echo 3 > /proc/sys/vm/drop_caches").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("drop_caches failed: %v", err))
	} else {
		ui.StatusOK(os.Stdout, "Kernel cache dropped")
	}

	fmt.Println("  Resetting swap space...")
	_, _, availRAM, usedSwap := linuxMemStats()
	if availRAM <= usedSwap {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("Available RAM (%d MB) < Used Swap (%d MB)", availRAM, usedSwap))
		ui.StatusWarn(os.Stdout, "Skipped swap reset to prevent potential OOM risks.")
		fmt.Println("")
		return
	}
	if err := exec.Command("sudo", "swapoff", "-a").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("swapoff failed: %v", err))
	} else if err := exec.Command("sudo", "swapon", "-a").Run(); err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("swapon failed: %v", err))
	} else {
		ui.StatusOK(os.Stdout, "Swap space reset successfully")
	}
	fmt.Println("")
}

func cleanLinuxChromeCache(home string) {
	c := ui.Colors()
	fmt.Printf("  %s── Google Chrome Cache ──%s\n", c.Yellow, c.Reset)
	ui.PrintDim(os.Stdout, "Note: Running Chrome instances will be terminated.")
	if !ui.ConfirmYes(os.Stdout, "  Clean Google Chrome cache? [y/N] ") {
		fmt.Println("")
		ui.PrintDim(os.Stdout, "Chrome cache cleanup skipped.")
		fmt.Println("")
		return
	}

	fmt.Println("")
	fmt.Println("  Closing Chrome and clearing caches...")
	if exec.Command("pgrep", "-x", "chrome").Run() == nil {
		if err := exec.Command("pkill", "-x", "chrome").Run(); err != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("terminating Chrome: %v", err))
		}
		time.Sleep(unixChromeCloseDelay)
	}
	warnCleanupErr(removeDirContents(filepath.Join(home, ".cache", "google-chrome")))
	chromeCfg := filepath.Join(home, ".config", "google-chrome")
	profiles, globErr := filepath.Glob(filepath.Join(chromeCfg, "Profile *"))
	if globErr != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("listing Chrome profiles: %v", globErr))
	}
	profiles = append([]string{filepath.Join(chromeCfg, "Default")}, profiles...)
	for _, prof := range profiles {
		info, err := os.Stat(prof)
		if err != nil || !info.IsDir() {
			continue
		}
		warnCleanupErr(removeDirContents(filepath.Join(prof, "Cache")))
		warnCleanupErr(removeDirContents(filepath.Join(prof, "Code Cache")))
		warnCleanupErr(removeDirContents(filepath.Join(prof, "GPUCache")))
		warnCleanupErr(removeDirContents(filepath.Join(prof, "Service Worker", "CacheStorage")))
		warnCleanupErr(removeDirContents(filepath.Join(prof, "Service Worker", "ScriptCache")))
	}
	ui.StatusOK(os.Stdout, "Chrome cache cleared")
	fmt.Println("")
}

func printTopMemoryProcesses() {
	c := ui.Colors()
	fmt.Printf("  %s── Top 10 Memory Consuming Processes ──%s\n", c.Yellow, c.Reset)
	out, err := exec.Command("ps", "aux", "--sort=-%mem").Output()
	if err != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("listing processes failed: %v", err))
		fmt.Println("")
		return
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := 0; i < len(lines) && i < topProcessLinesLimit; i++ {
		fmt.Printf("    %s\n", lines[i])
	}
	fmt.Println("")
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
	fmt.Println("reta clean")
	fmt.Println("")

	hasSudo := acquireSudoAccess()
	fmt.Println("")

	isSameFS := sameDevice("/", home)
	before := captureLinuxSnapshot(home, isSameFS)
	printLinuxSnapshot("Before Cleanup:", before, isSameFS)

	fmt.Printf("  %s── Safe Cleanup ──%s\n", c.Yellow, c.Reset)
	fmt.Println("  [1/9] Purging pip cache...")
	warnCleanupErr(purgePipCache(filepath.Join(home, ".cache", "pip")))
	ui.StatusOK(os.Stdout, "pip cache cleared")

	fmt.Println("  [2/9] Cleaning apt package cache...")
	cleanAptCache(hasSudo)

	fmt.Println("  [3/9] Removing Python cache files...")
	warnCleanupErr(cleanPythonCaches(home))
	ui.StatusOK(os.Stdout, "Python caches removed")

	fmt.Println("  [4/9] User trash bin...")
	cleanTrashDir(filepath.Join(home, ".local", "share", "Trash"))

	fmt.Println("  [5/9] Vacuuming system journal logs...")
	vacuumJournalLogs(hasSudo)

	fmt.Println("  [6/9] Removing disabled snap revisions...")
	cleanDisabledSnaps(hasSudo)

	fmt.Println("  [7/9] Clearing thumbnail cache...")
	warnCleanupErr(removeDirContents(filepath.Join(home, ".cache", "thumbnails")))
	ui.StatusOK(os.Stdout, "Thumbnail cache cleared")

	fmt.Println("  [8/9] Cleaning developer caches...")
	warnCleanupErr(removeCachePath(filepath.Join(home, ".cache", "pre-commit")))
	warnCleanupErr(removeCachePath(filepath.Join(home, ".cache", "go-build")))
	ui.StatusOK(os.Stdout, "Developer caches cleared")

	fmt.Println("  [9/9] Syncing disk buffers...")
	syscall.Sync()
	ui.StatusOK(os.Stdout, "Disk synced")
	fmt.Println("")

	runHeavyLinuxCleanup(hasSudo)
	cleanLinuxChromeCache(home)
	printTopMemoryProcesses()

	after := captureLinuxSnapshot(home, isSameFS)
	freedKB := int64(after.rootAvailKB) - int64(before.rootAvailKB)
	totalKB := int64(before.rootTotalKB)
	if !isSameFS {
		freedKB += int64(after.homeAvailKB) - int64(before.homeAvailKB)
		totalKB += int64(before.homeTotalKB)
	}
	ramFreedMB := after.memAvailMB - before.memAvailMB

	printLinuxSnapshot("After Cleanup:", after, isSameFS)
	printSummaryBox(freedKB, totalKB, ramFreedMB)
	ui.StatusOK(os.Stdout, "System cleanup completed.")
	ui.NextSteps([]string{"reta doctor      Verify system health"})
	return nil
}

func printSummaryBox(freedKB, totalKB, ramFreedMB int64) {
	c := ui.Colors()
	fmt.Printf("  %s┌────────────────────────────────────────┐%s\n", c.Bold, c.Reset)
	fmt.Printf("  %s│           CLEANUP SUMMARY              │%s\n", c.Bold, c.Reset)
	fmt.Printf("  %s└────────────────────────────────────────┘%s\n", c.Bold, c.Reset)

	if freedKB > 0 {
		var freedStr string
		if freedKB > kbPerGB {
			freedStr = fmt.Sprintf("%.2f GB", float64(freedKB)/kbPerGB)
		} else if freedKB > kbPerMB {
			freedStr = fmt.Sprintf("%.1f MB", float64(freedKB)/kbPerMB)
		} else {
			freedStr = fmt.Sprintf("%d KB", freedKB)
		}
		pct := 0.0
		if totalKB > 0 {
			pct = (float64(freedKB) / float64(totalKB)) * percentMultiplier
		}
		fmt.Printf("    • Disk Space Freed : %s%s%s (%.2f%% of monitored partition(s))\n", c.Green, freedStr, c.Reset, pct)
	} else {
		fmt.Println("    • Disk Space Freed : 0 B (No net change)")
	}

	if ramFreedMB > 0 {
		fmt.Printf("    • RAM Available Gain : %s+%d MB%s\n", c.Green, ramFreedMB, c.Reset)
	} else if ramFreedMB < 0 {
		fmt.Printf("    • RAM Available Gain : %s%d MB%s\n", c.Yellow, ramFreedMB, c.Reset)
	} else {
		fmt.Println("    • RAM Available Gain : 0 MB")
	}
	fmt.Println("")
}
