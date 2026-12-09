package main

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCLIOutputCommit(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	plain := filepath.Join(dir, "plain")
	encrypted := filepath.Join(dir, "cipher")
	output := filepath.Join(dir, "output")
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
	badOutput := filepath.Join(dir, "bad-output")
	if err := run([]string{"decrypt", "-in", encrypted, "-out", badOutput, "-key", key}); err == nil {
		t.Fatal("accepted invalid file")
	}
	if _, err := os.Stat(badOutput); !os.IsNotExist(err) {
		t.Fatalf("invalid output is present: %v", err)
	}
	if leftovers, err := filepath.Glob(filepath.Join(dir, ".eaf-stage-*")); err != nil || len(leftovers) > 0 {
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
	key, encrypted, decrypted := filepath.Join(dir, "key"), filepath.Join(dir, "sealed"), filepath.Join(dir, "result.tar")
	for _, args := range [][]string{
		{"keygen", "-out", key},
		{"encrypt-dir", "-key", key, "-in", input, "-out", encrypted},
		{"decrypt", "-key", key, "-in", encrypted, "-out", decrypted},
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
	first, second, key := filepath.Join(dir, "first"), filepath.Join(dir, "second"), filepath.Join(dir, "key")
	if err := os.WriteFile(first, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"keygen", "-out", key},
		{"encrypt-batch", "-key", key, "-out", encrypted, "--", first, second},
		{"decrypt-batch", "-key", key, "-out", restored, "--", filepath.Join(encrypted, "first.eaf"), filepath.Join(encrypted, "second.eaf")},
	} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	for name, expected := range map[string]string{"first": "one", "second": "two"} {
		data, err := os.ReadFile(filepath.Join(restored, name))
		if err != nil || string(data) != expected {
			t.Fatalf("%s: %q, %v", name, data, err)
		}
	}
}
