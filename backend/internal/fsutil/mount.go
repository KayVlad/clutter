package fsutil

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const stRdOnly = 0x1 // ST_RDONLY on Linux statfs

// IsMountPoint reports whether absPath is a mountpoint (including Linux bind mounts
// inside Docker/Podman where st.Dev may match the parent device).
func IsMountPoint(absPath string) bool {
	abs, err := filepath.Abs(absPath)
	if err != nil {
		return false
	}
	abs = filepath.Clean(abs)
	parent := filepath.Dir(abs)
	if parent == abs {
		return true
	}

	// Primary check: /proc/self/mountinfo accurately lists all bind mounts & volumes.
	if mounts, ok := readMountInfo(); ok {
		if _, exists := mounts[abs]; exists {
			return true
		}
	}

	// Fallback: compare device ID against parent directory.
	st, err := os.Stat(abs)
	if err != nil {
		return false
	}
	pst, err := os.Stat(parent)
	if err != nil {
		return false
	}
	s1, ok1 := st.Sys().(*syscall.Stat_t)
	s2, ok2 := pst.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 {
		return false
	}
	return s1.Dev != s2.Dev
}

// IsReadOnlyMountFromProc checks /proc/self/mountinfo ONLY (pure kernel memory,
// zero disk I/O / zero HDD spinup!) to see if absPath is inside a read-only mount.
func IsReadOnlyMountFromProc(absPath string) bool {
	abs, err := filepath.Abs(absPath)
	if err != nil {
		return false
	}
	cleanAbs := filepath.Clean(abs)
	mounts, ok := readMountInfo()
	if !ok {
		return false
	}
	bestLen := -1
	bestRO := false
	for mp, isRO := range mounts {
		if cleanAbs == mp || (mp == "/" && strings.HasPrefix(cleanAbs, "/")) || strings.HasPrefix(cleanAbs, mp+"/") {
			if len(mp) > bestLen {
				bestLen = len(mp)
				bestRO = isRO
			}
		}
	}
	return bestLen >= 0 && bestRO
}

// IsReadOnlyMount reports whether the filesystem or bind mount containing absPath is read-only.
func IsReadOnlyMount(absPath string) bool {
	if IsReadOnlyMountFromProc(absPath) {
		return true
	}
	var sfs syscall.Statfs_t
	if err := syscall.Statfs(absPath, &sfs); err != nil {
		return false
	}
	return sfs.Flags&stRdOnly != 0
}

// DiskSpace returns total and available bytes for the filesystem containing absPath.
func DiskSpace(absPath string) (totalBytes uint64, freeBytes uint64, ok bool) {
	var sfs syscall.Statfs_t
	if err := syscall.Statfs(absPath, &sfs); err != nil || sfs.Bsize <= 0 {
		return 0, 0, false
	}
	bsize := uint64(sfs.Bsize)
	return sfs.Blocks * bsize, sfs.Bavail * bsize, true
}

func readMountInfo() (map[string]bool, bool) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, false
	}
	defer f.Close()

	mounts := make(map[string]bool)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		mp := unescapeMountPath(fields[4])
		opts := strings.Split(fields[5], ",")
		isRO := false
		for _, o := range opts {
			if o == "ro" {
				isRO = true
				break
			}
		}
		mounts[filepath.Clean(mp)] = isRO
	}
	return mounts, true
}

func unescapeMountPath(s string) string {
	r := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return r.Replace(s)
}
