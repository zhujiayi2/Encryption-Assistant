package output

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	stagePrefix = ".eaf-stage-"
	stageMarker = "owner.lock"
	stageMagic  = "Encryption Assistant staging v1\n"
	staleAge    = 24 * time.Hour
)

// sweepStale scans only the user-selected output directory. It ignores
// unknown names, legacy stages, young stages and stages owned by active jobs.
func sweepStale(parent string, now time.Time) {
	dir, err := os.Open(parent)
	if err != nil {
		return
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(128)
		for _, entry := range entries {
			if !entry.IsDir() || !stageName(entry.Name()) {
				continue
			}
			sweepStage(filepath.Join(parent, entry.Name()), now)
		}
		if err != nil {
			return
		}
	}
}

func stageName(name string) bool {
	suffix, ok := strings.CutPrefix(name, stagePrefix)
	if !ok || len(suffix) == 0 || len(suffix) > 10 {
		return false
	}
	for _, c := range suffix {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func sweepStage(path string, now time.Time) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return
	}
	defer root.Close()
	info, err := root.Lstat(stageMarker)
	if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < staleAge {
		return
	}
	marker, err := root.OpenFile(stageMarker, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer marker.Close()
	current, err := marker.Stat()
	if err != nil || !os.SameFile(info, current) || lockStage(marker) != nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(marker, int64(len(stageMagic)+1)))
	if err != nil || string(data) != stageMagic {
		return
	}
	staged, err := root.Lstat("data")
	if err == nil {
		if !staged.Mode().IsRegular() || root.Remove("data") != nil {
			return
		}
	} else if !os.IsNotExist(err) {
		return
	}
	// Windows requires closing the lock handle before removing its entry.
	if marker.Close() != nil || root.Remove(stageMarker) != nil {
		return
	}
	root.Close()
	os.Remove(path)
}
