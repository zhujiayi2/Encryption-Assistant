package output

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func stage(parent string) (*os.File, func(), error) { return namedStage(parent) }
func prepareStageDir(string) error                  { return nil }

func publish(ctx context.Context, file *os.File, path string) error {
	err := unix.RenamexNp(file.Name(), path, unix.RENAME_EXCL)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		return errNoAtomicPublish
	}
	return err
}
