package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"encryption-assistant/internal/client"
	"encryption-assistant/internal/container"
	"encryption-assistant/internal/folder"
	"encryption-assistant/internal/output"
	"encryption-assistant/internal/policy"
	"golang.org/x/term"
)

var version = "dev"

const usage = `  encryption-assistant ui
  encryption-assistant keygen [-protect] -out file.key
  encryption-assistant keyprotect -key file.key -out protected.key
  encryption-assistant encrypt -key file.key -in input -out output.eaf
  encryption-assistant encrypt-envelope [-pad] -key file.key -in input -out output.eaf
  encryption-assistant encrypt-dir -key file.key -in folder -out folder.tar.eaf
  encryption-assistant decrypt -key file.key -in input.eaf -out output
  encryption-assistant verify -key file.key -in input.eaf
  encryption-assistant encrypt-batch -key file.key -out dir -- file1 file2
  encryption-assistant decrypt-batch -key file.key -out dir -- file1.eaf file2.eaf
  encryption-assistant update -trust-key update.pub [-out update.zip]

Starting without arguments opens the desktop app.

New key passphrases need at least 8 characters, including an uppercase
letter, a lowercase letter and a special character (e.g. ! @ # $ % & *).
`

func main() {
	args := os.Args[1:]
	ctx := context.Background()
	if len(args) > 0 && args[0] != "ui" {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
	}
	if err := runOperation(ctx, args, nil, readPassphrase); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	return runOperation(context.Background(), args, nil, readPassphrase)
}

func runOperation(ctx context.Context, args []string, progress func(int), prompt func(string) ([]byte, error)) error {
	if len(args) == 0 {
		return client.Run(runOperation)
	}
	command := args[0]
	rules, err := policy.Load()
	if err != nil {
		return fmt.Errorf("load local policy: %w", err)
	}
	switch command {
	case "update":
		if rules.DisableUpdates {
			return errors.New("updates are disabled by local policy")
		}
		return runUpdate(ctx, args[1:])
	case "share-keygen", "share-encrypt", "share-decrypt":
		return fmt.Errorf("%s was removed in v0.3.0; recipient sharing is no longer supported", command)
	}
	if command == "help" || command == "--help" || command == "-h" {
		fmt.Printf("Encryption Assistant | %s\n\n%s", version, usage)
		return nil
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	var inputPath, outputPath, keyPath string
	var protect, pad bool
	switch command {
	case "ui":
	case "keygen":
		flags.StringVar(&outputPath, "out", "", "new key file")
		flags.BoolVar(&protect, "protect", false, "protect the new key with a passphrase")
	case "keyprotect":
		flags.StringVar(&outputPath, "out", "", "new protected key file")
		flags.StringVar(&keyPath, "key", "", "existing key file")
	case "encrypt-batch", "decrypt-batch":
		flags.StringVar(&outputPath, "out", "", "destination directory")
		flags.StringVar(&keyPath, "key", "", "key file")
	case "encrypt", "encrypt-envelope", "encrypt-dir", "decrypt", "verify":
		flags.StringVar(&inputPath, "in", "", "input file")
		if command == "encrypt-envelope" {
			flags.BoolVar(&pad, "pad", false, "pad the encrypted payload length")
		}
		if command != "verify" {
			flags.StringVar(&outputPath, "out", "", "new output file")
		}
		flags.StringVar(&keyPath, "key", "", "key file")
	default:
		return fmt.Errorf("unknown command %q; see --help", command)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	batch := command == "encrypt-batch" || command == "decrypt-batch"
	if !batch && flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if command == "ui" {
		return client.Run(runOperation)
	}
	if command != "verify" && !batch {
		if outputPath == "" {
			return errors.New("-out is required")
		}
		if err := output.Check(outputPath); err != nil {
			return err
		}
	}
	if command == "keygen" {
		key, err := container.NewKey()
		defer clear(key[:])
		if err != nil {
			return err
		}
		return saveKey(ctx, outputPath, key, protect || rules.RequireProtectedKeys, prompt)
	}
	if keyPath == "" || (command != "keyprotect" && !batch && inputPath == "") {
		return errors.New("a key file and, for file operations, -in are required")
	}
	key, err := loadKey(keyPath, prompt, rules.RequireProtectedKeys && command != "keyprotect")
	defer clear(key[:])
	if err != nil {
		return err
	}
	if command == "keyprotect" {
		return saveKey(ctx, outputPath, key, true, prompt)
	}
	if batch {
		return runBatch(ctx, strings.TrimSuffix(command, "-batch"), flags.Args(), outputPath, key, rules.RequirePaddedEnvelope)
	}
	if pad || (rules.RequirePaddedEnvelope && (command == "encrypt" || command == "encrypt-envelope")) {
		command = "encrypt-envelope-padded"
	}
	if rules.RequirePaddedEnvelope && command == "encrypt-dir" {
		command = "encrypt-dir-padded"
	}
	return runFile(ctx, command, inputPath, outputPath, key, progress)
}

func runBatch(ctx context.Context, command string, inputs []string, destination string, key container.Key, requirePadding bool) error {
	defer clear(key[:])
	if len(inputs) == 0 || destination == "" {
		return errors.New("batch operation requires -out and at least one input")
	}
	dir, err := os.Stat(destination)
	if err != nil {
		return err
	}
	if !dir.IsDir() {
		return errors.New("batch output must be a directory")
	}
	outputs := make([]string, 0, len(inputs))
	seen := make(map[string]bool)
	for _, source := range inputs {
		info, err := os.Stat(source)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("input must be a regular file: %s", source)
		}
		name := filepath.Base(source)
		target := name + ".eaf"
		if command == "decrypt" {
			target = name + ".decrypted"
			if strings.HasSuffix(name, ".eaf") && len(name) > 4 {
				target = strings.TrimSuffix(name, ".eaf")
			}
		}
		if target == "." || target == ".." {
			return fmt.Errorf("invalid batch output name: %s", target)
		}
		// Detect case-only duplicates before processing, including on volumes with
		// case-insensitive filename matching.
		canonical := strings.ToLower(target)
		if seen[canonical] {
			return fmt.Errorf("duplicate output name: %s", target)
		}
		seen[canonical] = true
		path := filepath.Join(destination, target)
		if err := output.Check(path); err != nil {
			return err
		}
		outputs = append(outputs, path)
	}
	if command == "encrypt" && requirePadding {
		command = "encrypt-envelope-padded"
	}
	for i, source := range inputs {
		if err := runFile(ctx, command, source, outputs[i], key, nil); err != nil {
			return fmt.Errorf("processed %d of %d files; %s: %w", i, len(inputs), source, err)
		}
	}
	return nil
}

func runFile(ctx context.Context, command, inputPath, outputPath string, key container.Key, progress func(int)) error {
	defer clear(key[:])
	if command == "encrypt-dir" || command == "encrypt-dir-padded" {
		input, err := folder.Open(inputPath)
		if err != nil {
			return err
		}
		defer input.Close()
		return output.WriteContext(ctx, outputPath, func(dst io.Writer) error {
			archive, stop := input.Stream(ctx)
			defer stop()
			reader := &operationReader{ctx: ctx, source: archive, total: uint64(input.Size), progress: progress}
			if command == "encrypt-dir-padded" {
				return container.EncryptPaddedEnvelope(dst, reader, input.Size, key)
			}
			return container.Encrypt(dst, reader, input.Size, key)
		})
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
	reader := &operationReader{ctx: ctx, source: src, total: uint64(info.Size()), progress: progress}
	if command == "decrypt" {
		reader.total *= 2
	}
	if command == "verify" {
		if err := container.Verify(reader, key); err != nil {
			return err
		}
		fmt.Println("File authenticated.")
		return nil
	}
	verified := sha256.New()
	if command == "decrypt" {
		if err := container.Verify(io.TeeReader(reader, verified), key); err != nil {
			return errors.Join(err, ctx.Err())
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	return output.WriteContext(ctx, outputPath, func(dst io.Writer) error {
		switch command {
		case "encrypt":
			return container.Encrypt(dst, reader, info.Size(), key)
		case "encrypt-envelope":
			return container.EncryptEnvelope(dst, reader, info.Size(), key)
		case "encrypt-envelope-padded":
			return container.EncryptPaddedEnvelope(dst, reader, info.Size(), key)
		}
		current := sha256.New()
		if err := container.Decrypt(dst, io.TeeReader(reader, current), key); err != nil {
			return errors.Join(err, ctx.Err())
		}
		if !bytes.Equal(current.Sum(nil), verified.Sum(nil)) {
			return errors.New("input changed after verification")
		}
		return nil
	})
}

// loadKey opens a key file, asking again when a passphrase is wrong.
func loadKey(path string, prompt func(string) ([]byte, error), requireProtection bool) (container.Key, error) {
	text := client.PromptUnlock
	for attempt := 1; ; attempt++ {
		keyFile, err := os.Open(path)
		if err != nil {
			return container.Key{}, err
		}
		asked := false
		key, err := container.LoadKeyRequiringProtection(keyFile, func() ([]byte, error) {
			asked = true
			return prompt(text)
		}, requireProtection)
		keyFile.Close()
		if err == nil || !asked || attempt == passphraseAttempts || !errors.Is(err, container.ErrInvalidKeyFile) {
			return key, err
		}
		text = client.PromptUnlockRetry
	}
}

// passphraseAttempts bounds how often a new passphrase is asked for before
// key creation gives up.
const passphraseAttempts = 3

func saveKey(ctx context.Context, path string, key container.Key, protect bool, prompt func(string) ([]byte, error)) error {
	defer clear(key[:])
	data := key[:]
	if protect {
		passphrase, err := newPassphrase(prompt)
		defer clear(passphrase)
		if err != nil {
			return err
		}
		data, err = container.ProtectKey(key, passphrase)
		if err != nil {
			return err
		}
	}
	return output.WriteContext(ctx, path, func(dst io.Writer) error {
		_, err := dst.Write(data)
		return err
	})
}

// newPassphrase asks for a new passphrase and its confirmation, explaining
// what is wrong and asking again rather than failing on the first mistake.
func newPassphrase(prompt func(string) ([]byte, error)) ([]byte, error) {
	var problem error
	for range passphraseAttempts {
		if problem != nil {
			fmt.Fprintln(os.Stderr, problem)
		}
		passphrase, err := prompt(client.PromptNew)
		if err != nil {
			clear(passphrase)
			return nil, err
		}
		if problem = container.ValidatePassphrase(passphrase); problem != nil {
			clear(passphrase)
			continue
		}
		confirmation, err := prompt(client.PromptRepeat)
		same := bytes.Equal(passphrase, confirmation)
		clear(confirmation)
		if err != nil {
			clear(passphrase)
			return nil, err
		}
		if same {
			return passphrase, nil
		}
		clear(passphrase)
		problem = errors.New("the two passphrases do not match")
	}
	return nil, fmt.Errorf("no key was created: %w", problem)
}

func readPassphrase(prompt string) ([]byte, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, errors.New("a passphrase is needed, so run this command in an interactive terminal")
	}
	if prompt == client.PromptNew {
		fmt.Fprintln(os.Stderr, "Your passphrase needs:")
		for _, rule := range container.CheckPassphrase(nil) {
			fmt.Fprintln(os.Stderr, "  -", rule.Label)
		}
	}
	fmt.Fprint(os.Stderr, prompt)
	passphrase, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return passphrase, err
}

type operationReader struct {
	ctx         context.Context
	source      io.Reader
	total, read uint64
	progress    func(int)
}

func (r *operationReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.source.Read(buffer)
	r.read += uint64(n)
	if r.progress != nil && r.total > 0 {
		r.progress(min(99, int(float64(r.read)/float64(r.total)*100)))
	}
	return n, err
}
