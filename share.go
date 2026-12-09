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
	"strings"
	"unicode/utf8"

	"encryption-assistant/internal/output"
	"encryption-assistant/internal/policy"
	"encryption-assistant/internal/sharing"

	"filippo.io/age"
	"filippo.io/age/plugin"
)

type fileList []string

func (l *fileList) String() string { return strings.Join(*l, ", ") }
func (l *fileList) Set(value string) error {
	if len(*l) >= 32 {
		return errors.New("too many recipient files")
	}
	*l = append(*l, value)
	return nil
}

func runSharing(ctx context.Context, command string, args []string, prompt func(string) ([]byte, error)) error {
	return runSharingWithPolicy(ctx, command, args, prompt, policy.Policy{})
}

func runSharingWithPolicy(ctx context.Context, command string, args []string, prompt func(string) ([]byte, error), rules policy.Policy) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	var input, destination, identityPath, hardwareIdentity string
	var recipients, hardwareRecipients fileList
	switch command {
	case "share-keygen":
		flags.StringVar(&destination, "out", "", "new protected identity file")
	case "share-encrypt":
		flags.StringVar(&input, "in", "", "input file")
		flags.StringVar(&destination, "out", "", "new encrypted file")
		flags.Var(&recipients, "to", "recipient public key file, repeatable")
		flags.Var(&hardwareRecipients, "to-hardware", "YubiKey public recipient file, repeatable")
	case "share-decrypt":
		flags.StringVar(&input, "in", "", "encrypted file")
		flags.StringVar(&destination, "out", "", "new output file")
		flags.StringVar(&identityPath, "identity", "", "protected age identity file")
		flags.StringVar(&hardwareIdentity, "hardware-identity", "", "YubiKey identity file")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || destination == "" {
		return errors.New("-out is required and positional arguments are not supported")
	}
	if err := output.Check(destination); err != nil {
		return err
	}
	if command == "share-keygen" {
		return newSharingIdentity(ctx, destination, prompt)
	}
	if input == "" {
		return errors.New("-in is required")
	}
	src, err := os.Open(input)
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
	reader := &operationReader{ctx: ctx, source: src}
	ui := plugin.NewTerminalUI(pluginMessage, pluginMessage)
	if command == "share-encrypt" {
		count := len(recipients) + len(hardwareRecipients)
		if count == 0 {
			return errors.New("specify at least one sharing recipient")
		}
		if rules.RequiredSharingRecipient != "" {
			count++
		}
		if count < 1 || count > 32 {
			return errors.New("specify between 1 and 32 recipients")
		}
		var to []age.Recipient
		if rules.RequiredSharingRecipient != "" {
			required, err := sharing.Recipient(rules.RequiredSharingRecipient, false, ui)
			if err != nil {
				return fmt.Errorf("invalid policy sharing recipient: %w", err)
			}
			to = append(to, required)
		}
		for _, group := range []struct {
			files    fileList
			hardware bool
		}{{recipients, false}, {hardwareRecipients, true}} {
			for _, path := range group.files {
				data, err := readSharingMaterial(path)
				if err != nil {
					return err
				}
				value, err := sharing.Recipient(string(data), group.hardware, ui)
				if err != nil {
					return fmt.Errorf("recipient %s: %w", path, err)
				}
				to = append(to, value)
			}
		}
		return output.WriteContext(ctx, destination, func(dst io.Writer) error { return sharing.Encrypt(dst, reader, to) })
	}
	if (identityPath == "") == (hardwareIdentity == "") {
		return errors.New("specify exactly one of -identity or -hardware-identity")
	}
	var identity age.Identity
	if hardwareIdentity != "" {
		material, err := readSharingMaterial(hardwareIdentity)
		if err != nil {
			return err
		}
		defer clear(material)
		identity, err = sharing.HardwareIdentity(string(material), ui)
		if err != nil {
			return err
		}
	} else {
		identity, err = openSharingIdentity(identityPath, prompt)
		if err != nil {
			return err
		}
	}
	cached := &sharingIdentityCache{identity: identity}
	defer func() { clear(cached.key) }()
	first := sha256.New()
	if err := sharing.Decrypt(io.Discard, io.TeeReader(reader, first), cached); err != nil {
		return err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return output.WriteContext(ctx, destination, func(dst io.Writer) error {
		second := sha256.New()
		if err := sharing.Decrypt(dst, io.TeeReader(reader, second), cached); err != nil {
			return err
		}
		if !bytes.Equal(first.Sum(nil), second.Sum(nil)) {
			return errors.New("input changed after verification")
		}
		return nil
	})
}

// age authenticates the header again using the cached file key. Reusing it
// only for the second read avoids a second hardware touch.
type sharingIdentityCache struct {
	identity age.Identity
	key      []byte
}

func (c *sharingIdentityCache) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	if c.key != nil {
		return bytes.Clone(c.key), nil
	}
	key, err := c.identity.Unwrap(stanzas)
	if err != nil {
		return nil, err
	}
	c.key = bytes.Clone(key)
	return key, nil
}

func pluginMessage(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format, args...)
}

func readSharingMaterial(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("key input must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return nil, err
	}
	if len(data) > 4096 {
		return nil, errors.New("sharing key input exceeds 4096 bytes")
	}
	return data, nil
}

func newSharingIdentity(ctx context.Context, path string, prompt func(string) ([]byte, error)) error {
	private, err := age.GenerateX25519Identity()
	if err != nil {
		return err
	}
	passphrase, err := prompt("New key passphrase: ")
	defer clear(passphrase)
	if err != nil {
		return err
	}
	if !utf8.Valid(passphrase) || utf8.RuneCount(passphrase) < 16 || len(passphrase) > 1024 {
		return errors.New("passphrase must have at least 16 characters and be at most 1024 bytes")
	}
	repeated, err := prompt("Repeat key passphrase: ")
	defer clear(repeated)
	if err != nil {
		return err
	}
	if !bytes.Equal(repeated, passphrase) {
		return errors.New("passphrases do not match")
	}
	recipient, err := age.NewScryptRecipient(string(passphrase))
	if err != nil {
		return err
	}
	recipient.SetWorkFactor(18)
	data := []byte(private.String())
	defer clear(data)
	if err := output.WriteContext(ctx, path, func(dst io.Writer) error {
		return sharing.Encrypt(dst, bytes.NewReader(data), []age.Recipient{recipient})
	}); err != nil {
		return err
	}
	fmt.Println(private.Recipient().String())
	return nil
}

func openSharingIdentity(path string, prompt func(string) ([]byte, error)) (age.Identity, error) {
	data, err := readSharingMaterial(path)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	password, err := prompt("Key passphrase: ")
	defer clear(password)
	if err != nil {
		return nil, err
	}
	if len(password) == 0 || len(password) > 1024 {
		return nil, errors.New("invalid identity passphrase length")
	}
	identity, err := age.NewScryptIdentity(string(password))
	if err != nil {
		return nil, err
	}
	identity.SetMaxWorkFactor(18)
	reader, err := age.Decrypt(bytes.NewReader(data), identity)
	if err != nil {
		return nil, err
	}
	plain, err := io.ReadAll(io.LimitReader(reader, 129))
	defer clear(plain)
	if err != nil {
		return nil, err
	}
	if len(plain) > 128 {
		return nil, errors.New("invalid X25519 identity size")
	}
	return age.ParseX25519Identity(strings.TrimSpace(string(plain)))
}
