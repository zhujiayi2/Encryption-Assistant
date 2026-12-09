package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"encryption-assistant/internal/client"
	"encryption-assistant/internal/container"
)

const usage = `Encryption Assistant | v0.2.1

  encryption-assistant ui
  encryption-assistant keygen -out file.key
  encryption-assistant encrypt -key file.key -in input -out output.eaf
  encryption-assistant decrypt -key file.key -in input.eaf -out output

Starting without arguments opens the local client.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return client.Run(run)
	}
	command := args[0]
	if command == "help" || command == "--help" || command == "-h" {
		fmt.Print(usage)
		return nil
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	var inputPath, outputPath, keyPath string
	switch command {
	case "ui":
	case "keygen":
		flags.StringVar(&outputPath, "out", "", "new key file")
	case "encrypt", "decrypt":
		flags.StringVar(&inputPath, "in", "", "input file")
		flags.StringVar(&outputPath, "out", "", "new output file")
		flags.StringVar(&keyPath, "key", "", "32-byte key file")
	default:
		return fmt.Errorf("unknown command %q; see --help", command)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if command == "ui" {
		return client.Run(run)
	}
	if outputPath == "" {
		return errors.New("-out is required")
	}
	if command == "keygen" {
		key, err := container.NewKey()
		if err != nil {
			return err
		}
		return writeNew(outputPath, func(dst io.Writer) error {
			_, err := dst.Write(key[:])
			return err
		})
	}
	if inputPath == "" || keyPath == "" {
		return errors.New("-in and -key are required")
	}
	keyFile, err := os.Open(keyPath)
	if err != nil {
		return err
	}
	key, err := container.ReadKey(keyFile)
	keyFile.Close()
	if err != nil {
		return err
	}
	src, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("input must be a regular file")
	}
	return writeNew(outputPath, func(dst io.Writer) error {
		if command == "encrypt" {
			return container.Encrypt(dst, src, info.Size(), key)
		}
		return container.Decrypt(dst, src, key)
	})
}

func writeNew(path string, write func(io.Writer) error) error {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("output already exists: %s", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".eaf-partial-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := write(tmp); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Publish atomically without replacing a concurrently created destination.
	return os.Link(tmp.Name(), path)
}
