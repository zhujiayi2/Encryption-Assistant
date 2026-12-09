package update

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Install downloads a verified archive and installs a side-by-side version.
// It never replaces a running executable or launches downloaded code.
func Install(ctx context.Context, root, target string, offer Offer) (string, error) {
	packageFile, err := os.CreateTemp(root, ".update-package-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(packageFile.Name())
	defer packageFile.Close()
	if err := Download(ctx, packageFile, offer); err != nil {
		return "", err
	}
	archive, err := zip.NewReader(packageFile, offer.Artifact.Size)
	if err != nil {
		return "", err
	}
	return installVerifiedArchive(ctx, root, target, offer.Version, archive)
}

func installVerifiedArchive(ctx context.Context, root, target, version string, archive *zip.Reader) (string, error) {
	if _, err := parseVersion(version); err != nil {
		return "", err
	}
	files, err := requiredAssets(target)
	if err != nil {
		return "", err
	}
	selected := make(map[string]*zip.File)
	var expanded uint64
	for _, file := range archive.File {
		if _, ok := files[file.Name]; !ok {
			continue
		}
		if selected[file.Name] != nil || !file.Mode().IsRegular() || file.UncompressedSize64 > maxArtifact-expanded {
			return "", errors.New("invalid or oversized update archive entry")
		}
		expanded += file.UncompressedSize64
		selected[file.Name] = file
	}
	if len(selected) != len(files) {
		return "", errors.New("update archive is missing an application file")
	}
	destination := filepath.Join(root, "encryption-assistant-"+version)
	if err := os.Mkdir(destination, 0700); err != nil {
		return "", err
	}
	finished := false
	defer func() {
		if !finished {
			os.RemoveAll(destination)
		}
	}()
	for name, mode := range files {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		outputPath := filepath.Join(destination, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(outputPath), 0700); err != nil {
			return "", err
		}
		if err := extractAsset(outputPath, mode, selected[name]); err != nil {
			return "", err
		}
	}
	finished = true
	return destination, nil
}

func requiredAssets(target string) (map[string]os.FileMode, error) {
	switch {
	case strings.HasPrefix(target, "linux-"):
		return map[string]os.FileMode{"encryption-assistant": 0700}, nil
	case strings.HasPrefix(target, "windows-"):
		return map[string]os.FileMode{"Encryption Assistant.exe": 0700, "encryption-assistant.exe": 0700}, nil
	case strings.HasPrefix(target, "macos-"):
		return map[string]os.FileMode{
			"Encryption Assistant.app/Contents/Info.plist":                0600,
			"Encryption Assistant.app/Contents/MacOS/EncryptionAssistant": 0700,
			"encryption-assistant":                                        0700,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported update platform: %s", target)
	}
}

func extractAsset(path string, mode os.FileMode, entry *zip.File) (err error) {
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dst.Close()) }()
	n, err := io.Copy(dst, io.LimitReader(src, int64(entry.UncompressedSize64)+1))
	if err != nil {
		return err
	}
	if uint64(n) != entry.UncompressedSize64 {
		return errors.New("update archive entry has an incorrect length")
	}
	return dst.Sync()
}
