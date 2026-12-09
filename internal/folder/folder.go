// Package folder streams a directory as an uncompressed tar archive.
package folder

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"strings"
)

type entry struct {
	path   string
	info   fs.FileInfo
	header *tar.Header
}

type Folder struct {
	*os.Root
	entries []entry
	Size    int64
}

type counter int64

func (c *counter) Write(data []byte) (int, error) {
	*c += counter(len(data))
	return len(data), nil
}

func Open(path string) (*Folder, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	folder := &Folder{Root: root, Size: 1024}
	err = fs.WalkDir(root.FS(), ".", func(relative string, item fs.DirEntry, err error) error {
		if err != nil || relative == "." {
			return err
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		mode := info.Mode()
		if !info.IsDir() && !mode.IsRegular() {
			return fmt.Errorf("unsupported folder entry: %s", relative)
		}
		if strings.Contains(relative, "\\") {
			return fmt.Errorf("folder entry contains a backslash: %s", relative)
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = relative
		header.Mode &= 0777
		if info.IsDir() {
			header.Name += "/"
		}
		header.Uid, header.Gid, header.Uname, header.Gname = 0, 0, "", ""
		var headerBytes counter
		if err := tar.NewWriter(&headerBytes).WriteHeader(header); err != nil {
			return err
		}
		if header.Size < 0 || header.Size > math.MaxInt64-511 {
			return fmt.Errorf("folder entry too large: %s", relative)
		}
		padded := (header.Size + 511) &^ 511
		if folder.Size > math.MaxInt64-int64(headerBytes) || padded > math.MaxInt64-folder.Size-int64(headerBytes) {
			return fmt.Errorf("folder archive is too large")
		}
		folder.Size += int64(headerBytes) + padded
		folder.entries = append(folder.entries, entry{relative, info, header})
		return nil
	})
	if err != nil {
		root.Close()
		return nil, err
	}
	return folder, nil
}

func (f *Folder) Stream(ctx context.Context) (*io.PipeReader, func()) {
	r, w := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.CloseWithError(f.write(ctx, w))
	}()
	return r, func() {
		r.Close()
		<-done
	}
}

func (f *Folder) write(ctx context.Context, dst io.Writer) error {
	writer := tar.NewWriter(dst)
	for _, item := range f.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writer.WriteHeader(item.header); err != nil {
			return err
		}
		if item.info.IsDir() {
			continue
		}
		if err := f.writeFile(writer, item); err != nil {
			return err
		}
	}
	return writer.Close()
}

func (f *Folder) writeFile(dst io.Writer, item entry) error {
	src, err := openFile(f.Root, item.path)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := checkFile(src, item); err != nil {
		return err
	}
	if _, err := io.CopyN(dst, src, item.header.Size); err != nil {
		return err
	}
	return checkFile(src, item)
}

func checkFile(src *os.File, item entry) error {
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, item.info) ||
		info.Size() != item.info.Size() || !info.ModTime().Equal(item.info.ModTime()) {
		return fmt.Errorf("input changed while archiving: %s", item.path)
	}
	return nil
}
