//go:build linux || darwin

package clean

import (
	"syscall"
	"time"

	"github.com/eraygdev/reta-toolkit/internal/fsutil"
)

const (
	kbPerGB              = 1024 * 1024
	topProcessLinesLimit = 11
	unixChromeCloseDelay = 2 * time.Second
)

func unixDiskStats(path string) (usedGB, availGB float64, availKB, totalKB uint64, pctUsed float64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return 0, 0, 0, 0, 0
	}
	bsize := uint64(st.Bsize)
	totalBytes := st.Blocks * bsize
	availBytes := st.Bavail * bsize
	usedBytes := (st.Blocks - st.Bfree) * bsize
	totalKB = totalBytes / fsutil.BytesPerKB
	availKB = availBytes / fsutil.BytesPerKB
	usedGB = float64(usedBytes) / fsutil.BytesPerGB
	availGB = float64(availBytes) / fsutil.BytesPerGB
	pctUsed = (float64(usedBytes) / float64(totalBytes)) * 100
	return
}
