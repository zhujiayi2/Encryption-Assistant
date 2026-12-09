//go:build linux || darwin

package folder

import (
	"os"

	"golang.org/x/sys/unix"
)

func openFile(root *os.Root, path string) (*os.File, error) {
	return root.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
}
