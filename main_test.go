package main

import (
	"bytes"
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
	if leftovers, err := filepath.Glob(filepath.Join(dir, ".eaf-partial-*")); err != nil || len(leftovers) > 0 {
		t.Fatalf("unexpected staging files: %v (%v)", leftovers, err)
	}
}
