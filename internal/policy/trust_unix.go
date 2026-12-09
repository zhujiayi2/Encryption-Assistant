//go:build linux || darwin

package policy

import (
	"os"
	"syscall"
)

func trusted(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == 0 && info.Mode().Perm()&0022 == 0
}
