//go:build darwin

package clean

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

func cleanDarwinChromeCache(home string) {
	palette := ui.Colors()
	fmt.Printf("  %s── Google Chrome Cache ──%s\n", palette.Yellow, palette.Reset)
	ui.PrintDim(os.Stdout, "Note: Running Chrome instances will be terminated.")
	if !ui.ConfirmYes(os.Stdout, "  Clean Google Chrome cache? [y/N] ") {
		fmt.Println("")
		ui.PrintDim(os.Stdout, "Chrome cache cleanup skipped.")
		return
	}
	fmt.Println("")
	if exec.Command("pgrep", "-x", "Google Chrome").Run() == nil {
		if err := exec.Command("pkill", "-x", "Google Chrome").Run(); err != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("terminating Chrome: %v", err))
		}
		time.Sleep(unixChromeCloseDelay)
	}
	warnCleanupErr(removeDirContents(filepath.Join(home, "Library", "Caches", "Google", "Chrome")))
	chromeApp := filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	profiles, globErr := filepath.Glob(filepath.Join(chromeApp, "Profile *"))
	if globErr != nil {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("listing Chrome profiles: %v", globErr))
	}
	profiles = append([]string{filepath.Join(chromeApp, "Default")}, profiles...)
	for _, prof := range profiles {
		if info, err := os.Stat(prof); err == nil && info.IsDir() {
			warnCleanupErr(removeDirContents(filepath.Join(prof, "Code Cache")))
			warnCleanupErr(removeDirContents(filepath.Join(prof, "GPUCache")))
			warnCleanupErr(removeDirContents(filepath.Join(prof, "Service Worker", "CacheStorage")))
		}
	}
	ui.StatusOK(os.Stdout, "Chrome cache cleared")
}

func runPlatformClean() error {
	palette := ui.Colors()
	home, err := paths.HomeDir()
	if err != nil {
		return cli.Wrap(1, err, "resolving home directory")
	}
	if home == "" {
		return cli.Exit(1, "home directory path is empty")
	}
	fmt.Println("reta clean")
	fmt.Println("")

	rUsedBefore, rAvailBefore, beforeAvailKB, totalKB, rPctBefore := unixDiskStats(home)

	fmt.Printf("  %sBefore Cleanup:%s\n", palette.Bold, palette.Reset)
	fmt.Printf("    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", rUsedBefore, rAvailBefore, rPctBefore)
	fmt.Println("")

	fmt.Printf("  %s── Safe Cleanup ──%s\n", palette.Yellow, palette.Reset)

	fmt.Println("  [1/5] Purging pip cache...")
	warnCleanupErr(purgePipCache(
		filepath.Join(home, ".cache", "pip"),
		filepath.Join(home, "Library", "Caches", "pip"),
	))
	ui.StatusOK(os.Stdout, "pip cache cleared")

	fmt.Println("  [2/5] Cleaning Homebrew cache...")
	if _, err := exec.LookPath("brew"); err == nil {
		if err := exec.Command("brew", "cleanup", "-s").Run(); err != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("brew cleanup failed: %v", err))
		} else {
			ui.StatusOK(os.Stdout, "Homebrew cache cleaned")
		}
	} else {
		ui.PrintDim(os.Stdout, "Homebrew cleanup skipped.")
	}

	fmt.Println("  [3/5] Removing Python cache files...")
	warnCleanupErr(cleanPythonCaches(home))
	ui.StatusOK(os.Stdout, "Python caches removed")

	fmt.Println("  [4/5] User trash bin...")
	trashDir := filepath.Join(home, ".Trash")
	if entries, err := os.ReadDir(trashDir); err == nil && len(entries) > 0 {
		if ui.ConfirmYes(os.Stdout, "    Empty user trash bin permanently? [y/N] ") {
			warnCleanupErr(removeDirContents(trashDir))
			ui.StatusOK(os.Stdout, "Trash emptied")
		} else {
			ui.PrintDim(os.Stdout, "Trash cleanup skipped.")
		}
	} else {
		ui.PrintDim(os.Stdout, "Trash is already empty.")
	}

	fmt.Println("  [5/5] Cleaning developer caches...")
	warnCleanupErr(removeCachePath(filepath.Join(home, ".cache", "pre-commit")))
	warnCleanupErr(removeCachePath(filepath.Join(home, ".cache", "go-build")))
	warnCleanupErr(removeCachePath(filepath.Join(home, "Library", "Caches", "go-build")))
	ui.StatusOK(os.Stdout, "Developer caches cleared")
	fmt.Println("")

	cleanDarwinChromeCache(home)
	fmt.Println("")

	fmt.Printf("  %s── Top 10 Memory Consuming Processes ──%s\n", palette.Yellow, palette.Reset)
	if out, psErr := exec.Command("ps", "aux", "-m").Output(); psErr == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for i := 0; i < len(lines) && i < topProcessLinesLimit; i++ {
			fmt.Printf("    %s\n", lines[i])
		}
	}
	fmt.Println("")

	rUsedAfter, rAvailAfter, afterAvailKB, _, rPctAfter := unixDiskStats(home)
	freedKB := int64(afterAvailKB) - int64(beforeAvailKB)
	fmt.Printf("  %sAfter Cleanup:%s\n", palette.Bold, palette.Reset)
	fmt.Printf("    Disk:         Used: %.1fG / Free: %.1fG (%.0f%% used)\n", rUsedAfter, rAvailAfter, rPctAfter)
	fmt.Println("")
	if freedKB > 0 && totalKB > 0 {
		pct := (float64(freedKB) / float64(totalKB)) * percentMultiplier
		fmt.Printf("    • Disk Space Freed : %s%.1f MB%s (%.2f%%)\n\n", palette.Green, float64(freedKB)/kbPerMB, palette.Reset, pct)
	} else {
		fmt.Print("    • Disk Space Freed : 0 B (No net change)\n\n")
	}

	ui.StatusOK(os.Stdout, "System cleanup completed.")
	ui.NextSteps([]string{"reta doctor      Verify system health"})
	return nil
}
