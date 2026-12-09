// Package output stages file contents before publishing a new path.
package output

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var errNoAtomicPublish = errors.New("filesystem does not support atomic publishing")

func Check(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%w: %s", os.ErrExist, path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("output parent is not a directory: %s", filepath.Dir(path))
	}
	return nil
}

func Write(path string, write func(io.Writer) error) error {
	return WriteContext(context.Background(), path, write)
}

func WriteContext(ctx context.Context, path string, write func(io.Writer) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := Check(path); err != nil {
		return err
	}
	parent := filepath.Dir(path)
	sweepStale(parent, time.Now())
	file, discard, err := stage(parent)
	if err != nil {
		return err
	}
	defer discard()
	if err := write(file); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err = publish(ctx, file, path)
	if errors.Is(err, errNoAtomicPublish) {
		err = publishCopy(ctx, file, path)
	}
	if err != nil {
		return err
	}
	if err := syncParent(parent); err != nil {
		return fmt.Errorf("output saved at %s but directory sync failed: %w", path, err)
	}
	return nil
}

func namedStage(parent string) (*os.File, func(), error) {
	dir, err := os.MkdirTemp(parent, stagePrefix+"*")
	if err != nil {
		return nil, nil, err
	}
	if err := prepareStageDir(dir); err != nil {
		os.Remove(dir)
		return nil, nil, err
	}
	markPath := filepath.Join(dir, stageMarker)
	marker, err := os.OpenFile(markPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		os.Remove(dir)
		return nil, nil, err
	}
	locked := lockStage(marker) == nil
	if locked {
		// A filesystem without locks still supports staging. Such stages remain
		// unmarked and are never automatically swept.
		if _, err := marker.WriteString(stageMagic); err != nil {
			marker.Close()
			os.Remove(markPath)
			os.Remove(dir)
			return nil, nil, err
		}
	}
	path := filepath.Join(dir, "data")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		marker.Close()
		os.Remove(markPath)
		os.Remove(dir)
		return nil, nil, err
	}
	return file, func() {
		file.Close()
		os.Remove(path)
		marker.Close()
		os.Remove(markPath)
		os.Remove(dir)
	}, nil
}

// publishCopy never overwrites an existing name. On filesystems without a
// no-replace move or link, readers may see the destination during this copy.
func publishCopy(ctx context.Context, src *os.File, path string) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	info, statErr := dst.Stat()
	defer func() {
		err = errors.Join(err, dst.Close())
		if err != nil && statErr == nil {
			if now, getErr := os.Lstat(path); getErr == nil && os.SameFile(info, now) {
				err = errors.Join(err, os.Remove(path))
			}
		}
	}()
	if statErr != nil {
		return statErr
	}
	if _, err := io.Copy(dst, cancelReader{ctx, src}); err != nil {
		return err
	}
	return dst.Sync()
}

type cancelReader struct {
	ctx context.Context
	io.Reader
}

func (r cancelReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buffer)
}
