package client

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"encryption-assistant/internal/output"
)

func writeZip(ctx context.Context, destination string, ops []operation, execute func(int, []string) error) error {
	for _, op := range ops {
		if strings.ContainsAny(op.target, `/\:`) {
			return fmt.Errorf("invalid ZIP entry name %q", op.target)
		}
	}
	dir, err := os.MkdirTemp("", "encryption-assistant-zip-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "encrypted")
	return output.WriteContext(ctx, destination, func(w io.Writer) error {
		archive := zip.NewWriter(w)
		for i, op := range ops {
			if err := execute(i, append(op.args, "-out", path)); err != nil {
				return err
			}
			if err := addZipEntry(ctx, archive, op.target, path); err != nil {
				return err
			}
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		return archive.Close()
	})
}

func addZipEntry(ctx context.Context, archive *zip.Writer, name, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, zipSource{ctx, file})
	return err
}

type zipSource struct {
	ctx context.Context
	io.Reader
}

func (src zipSource) Read(p []byte) (int, error) {
	if err := src.ctx.Err(); err != nil {
		return 0, err
	}
	return src.Reader.Read(p)
}
