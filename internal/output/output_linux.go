package output

import (
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func stage(parent string) (*os.File, func(), error) {
	fd, err := unix.Open(parent, unix.O_TMPFILE|unix.O_RDWR|unix.O_CLOEXEC, 0600)
	if err == nil {
		file := os.NewFile(uintptr(fd), "")
		return file, func() { file.Close() }, nil
	}
	return namedStage(parent)
}

func prepareStageDir(string) error { return nil }

func publish(ctx context.Context, file *os.File, path string) error {
	if file.Name() == "" {
		fd := int(file.Fd())
		err := unix.Linkat(fd, "", unix.AT_FDCWD, path, unix.AT_EMPTY_PATH)
		if err == nil || errors.Is(err, os.ErrExist) {
			return err
		}
		err = unix.Linkat(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", fd), unix.AT_FDCWD, path, unix.AT_SYMLINK_FOLLOW)
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EXDEV) || errors.Is(err, unix.EPERM) {
			return errNoAtomicPublish
		}
		return err
	}
	err := unix.Renameat2(unix.AT_FDCWD, file.Name(), unix.AT_FDCWD, path, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
		return errNoAtomicPublish
	}
	return err
}
