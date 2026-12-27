package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"encryption-assistant/internal/client"
	"encryption-assistant/internal/container"
)

func run(args []string) error {
	return runOperation(context.Background(), args, nil, func(string) ([]byte, error) {
		return []byte("Example-Battery Canoe"), nil
	})
}

func TestCLIOutputCommit(t *testing.T) {
	dir := t.TempDir()
	destination := dir
	if mounted := os.Getenv("EA_MOUNTED_TEST_DIR"); mounted != "" {
		var err error
		destination, err = os.MkdirTemp(mounted, "ea-test-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(destination); err != nil {
				t.Error(err)
			}
		})
	}
	key := filepath.Join(dir, "key")
	plain := filepath.Join(dir, "plain")
	encrypted := filepath.Join(destination, "cipher")
	output := filepath.Join(destination, "output")
	content := []byte("packaged file contents\x00\xff")
	if err := os.WriteFile(plain, content, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"keygen", "-out", key},
		{"encrypt", "-in", plain, "-out", encrypted, "-key", key},
		{"verify", "-in", encrypted, "-key", key},
		{"decrypt", "-in", encrypted, "-out", output, "-key", key},
	} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(output); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("CLI round trip failed: %v", err)
	}
	if err := run([]string{"keygen", "-out", output}); err == nil {
		t.Fatal("replaced existing file")
	}
	if got, err := os.ReadFile(output); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("existing output changed: %v", err)
	}
	badData, err := os.ReadFile(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	badData[len(badData)-1] ^= 1
	if err := os.WriteFile(encrypted, badData, 0600); err != nil {
		t.Fatal(err)
	}
	badOutput := filepath.Join(destination, "bad-output")
	if err := run([]string{"decrypt", "-in", encrypted, "-out", badOutput, "-key", key}); err == nil {
		t.Fatal("accepted invalid file")
	}
	if _, err := os.Stat(badOutput); !os.IsNotExist(err) {
		t.Fatalf("invalid output is present: %v", err)
	}
	if leftovers, err := filepath.Glob(filepath.Join(destination, ".eaf-stage-*")); err != nil || len(leftovers) > 0 {
		t.Fatalf("unexpected staging files: %v (%v)", leftovers, err)
	}
}

func TestEncryptDirectory(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input")
	if err := os.Mkdir(input, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(input, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(input, "payload.txt"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	key, encrypted, decrypted := filepath.Join(dir, "key"), filepath.Join(dir, "sealed"), filepath.Join(dir, "input.tar")
	for _, args := range [][]string{
		{"keygen", "-out", key},
		{"encrypt-dir", "-key", key, "-in", input, "-out", encrypted},
		{"decrypt", "-key", key, "-in", encrypted, "-out-dir", dir},
	} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.Open(decrypted)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader := tar.NewReader(file)
	dirEntry, err := reader.Next()
	if err != nil || dirEntry.Name != "empty/" {
		t.Fatalf("missing directory entry: %v, %v", dirEntry, err)
	}
	payloadEntry, err := reader.Next()
	if err != nil || payloadEntry.Name != "payload.txt" {
		t.Fatalf("missing payload entry: %v, %v", payloadEntry, err)
	}
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != "abc" {
		t.Fatalf("payload %q: %v", data, err)
	}
	if _, err := reader.Next(); err != io.EOF {
		t.Fatalf("unexpected tar record: %v", err)
	}
}

func TestBatchFileOperations(t *testing.T) {
	dir := t.TempDir()
	encrypted, restored := filepath.Join(dir, "encrypted"), filepath.Join(dir, "restored")
	for _, folder := range []string{encrypted, restored} {
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	first, second, key := filepath.Join(dir, "first.pdf"), filepath.Join(dir, "second.PDF"), filepath.Join(dir, "key")
	if err := os.WriteFile(first, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("a different length"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"keygen", "-out", key},
		{"encrypt-batch", "-key", key, "-out", encrypted, "--", first, second},
	} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(encrypted)
	if err != nil || len(entries) != 2 {
		t.Fatalf("encrypted outputs: %v (%v)", entries, err)
	}
	var ciphertexts []string
	var paddedSize int64
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".pdf") || strings.Contains(entry.Name(), "first") || strings.Contains(entry.Name(), "second") {
			t.Fatalf("non-private output: %s", entry.Name())
		}
		if paddedSize != 0 && info.Size() != paddedSize {
			t.Fatalf("small files should have the same padded length")
		}
		paddedSize = info.Size()
		ciphertexts = append(ciphertexts, filepath.Join(encrypted, entry.Name()))
	}
	renamed := filepath.Join(encrypted, "renamed.anything")
	if err := os.Rename(ciphertexts[0], renamed); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"decrypt", "-key", key, "-in", renamed, "-out-dir", restored}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"decrypt-batch", "-key", key, "-out", restored, "--", ciphertexts[1]}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"decrypt", "-key", key, "-in", renamed, "-out-dir", restored}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("restore should refuse an existing name: %v", err)
	}
	for name, expected := range map[string]string{"first.pdf": "one", "second.PDF": "a different length"} {
		data, err := os.ReadFile(filepath.Join(restored, name))
		if err != nil || string(data) != expected {
			t.Fatalf("%s: %q, %v", name, data, err)
		}
	}
}

// scripted answers prompts in order and records what was asked.
func scripted(answers ...string) (func(string) ([]byte, error), *[]string) {
	var asked []string
	return func(text string) ([]byte, error) {
		asked = append(asked, text)
		if len(answers) == 0 {
			return nil, io.EOF
		}
		next := answers[0]
		answers = answers[1:]
		return []byte(next), nil
	}, &asked
}

func TestProtectedKeyPassphraseRetries(t *testing.T) {
	dir := t.TempDir()
	key, plain, sealed := filepath.Join(dir, "k"), filepath.Join(dir, "p"), filepath.Join(dir, "p.eaf")
	if err := os.WriteFile(plain, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Too weak, then a mismatch, then right.
	prompt, asked := scripted("password", "Kopi-O kosong Example", "Kopi-O kosong Example!", "Kopi-O kosong Example", "Kopi-O kosong Example")
	if err := runOperation(context.Background(), []string{"keygen", "-out", key}, nil, prompt); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 5 {
		t.Fatalf("asked %q", *asked)
	}
	// A wrong passphrase is asked again rather than failing outright.
	prompt, asked = scripted("kopi-o kosong Example", "Kopi-O kosong Example")
	if err := runOperation(context.Background(), []string{"encrypt", "-key", key, "-in", plain, "-out", sealed}, nil, prompt); err != nil {
		t.Fatal(err)
	}
	if want := []string{client.PromptUnlock, client.PromptUnlockRetry}; !slices.Equal(*asked, want) {
		t.Fatalf("asked %q, want %q", *asked, want)
	}
	prompt, _ = scripted("a", "b", "c", "d")
	err := runOperation(context.Background(), []string{"verify", "-key", key, "-in", sealed}, nil, prompt)
	if !errors.Is(err, container.ErrInvalidKeyFile) {
		t.Fatalf("three wrong passphrases: %v", err)
	}
	// Weak passphrases three times in a row give up without writing a key.
	prompt, _ = scripted("weak", "weak", "weak")
	other := filepath.Join(dir, "other")
	if err := runOperation(context.Background(), []string{"keygen", "-out", other}, nil, prompt); err == nil {
		t.Fatal("created a key with a weak passphrase")
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatalf("key written anyway: %v", err)
	}
}

func TestSharingCommandsRemoved(t *testing.T) {
	for _, command := range []string{"share-keygen", "share-encrypt", "share-decrypt"} {
		if err := run([]string{command}); err == nil || !strings.Contains(err.Error(), "removed") {
			t.Fatalf("%s: %v", command, err)
		}
	}
}
