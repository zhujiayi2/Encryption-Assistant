package output

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func stage(parent string) (*os.File, func(), error) { return namedStage(parent) }

func prepareStageDir(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.SetFileAttributes(name, windows.FILE_ATTRIBUTE_HIDDEN)
}

func publish(ctx context.Context, file *os.File, path string) error {
	from, err := windows.UTF16PtrFromString(file.Name())
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// Close the original handle before moving on filesystems that do not
	// allow a rename while the staging file is open.
	if err := file.Close(); err != nil {
		return err
	}
	err = windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH)
	if errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION) {
		// The common copy path needs a readable handle. Keep closing and
		// reopening local to this platform, where it is needed for the move.
		src, openErr := os.Open(file.Name())
		if openErr != nil {
			return openErr
		}
		defer src.Close()
		return publishCopy(ctx, src, path)
	}
	return err
}

// MoveFileEx requests write-through. Windows has no portable directory fsync.
func syncParent(string) error { return nil }
