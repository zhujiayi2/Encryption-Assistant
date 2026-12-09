package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"encryption-assistant/internal/output"
	"encryption-assistant/internal/update"
)

func runUpdate(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	var keyFile, destination, stageDir string
	var interval time.Duration
	flags.StringVar(&keyFile, "trust-key", "", "trusted update public key in hexadecimal")
	flags.StringVar(&destination, "out", "", "verified update ZIP destination")
	flags.StringVar(&stageDir, "stage-dir", "", "directory where a verified update is automatically staged")
	flags.DurationVar(&interval, "interval", 0, "repeat update checks at this interval, 30m minimum")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || keyFile == "" {
		return errors.New("-trust-key is required")
	}
	if destination != "" && stageDir != "" {
		return errors.New("choose -out or -stage-dir")
	}
	if interval != 0 && (interval < 30*time.Minute || stageDir == "") {
		return errors.New("-interval requires -stage-dir and at least 30m")
	}
	if stageDir != "" {
		info, err := os.Stat(stageDir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("update stage must be a directory")
		}
	}
	file, err := os.Open(keyFile)
	if err != nil {
		return err
	}
	keyText, err := io.ReadAll(io.LimitReader(file, 129))
	file.Close()
	if err != nil {
		return err
	}
	if len(keyText) > 128 {
		return errors.New("trusted public key file is too large")
	}
	key, err := hex.DecodeString(string(bytes.TrimSpace(keyText)))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid trusted update public key")
	}
	for {
		offer, err := update.Check(ctx, ed25519.PublicKey(key), version, updateTarget(runtime.GOOS, runtime.GOARCH))
		if errors.Is(err, update.ErrCurrent) {
			if interval == 0 {
				fmt.Println(err)
				return nil
			}
			timer := time.NewTimer(interval)
			select {
			case <-timer.C:
				continue
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			}
		}
		if err != nil {
			return err
		}
		if stageDir != "" {
			destination = filepath.Join(stageDir, offer.Artifact.Name)
		}
		if destination == "" {
			fmt.Printf("Verified update %s: %s\n", offer.Version, offer.Artifact.Name)
			return nil
		}
		if err := output.WriteContext(ctx, destination, func(dst io.Writer) error { return update.Download(ctx, dst, offer) }); err != nil {
			return err
		}
		fmt.Printf("Verified update %s saved to %s\n", offer.Version, destination)
		return nil
	}
}

func updateTarget(os, arch string) string {
	switch os + "/" + arch {
	case "darwin/amd64":
		return "macos-intel-x86_64"
	case "darwin/arm64":
		return "macos-apple-silicon-arm64"
	case "linux/loong64":
		return "linux-loongarch64-cli"
	}
	if arch == "amd64" {
		arch = "x86_64"
	}
	return os + "-" + arch
}
