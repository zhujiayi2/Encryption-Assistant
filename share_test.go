package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"encryption-assistant/internal/sharing"
	"filippo.io/age"
)

func TestShareMultipleRecipients(t *testing.T) {
	dir := t.TempDir()
	input, encrypted := filepath.Join(dir, "plain"), filepath.Join(dir, "encrypted.age")
	message := []byte("offline sharing")
	if err := os.WriteFile(input, message, 0600); err != nil {
		t.Fatal(err)
	}
	prompt := func(string) ([]byte, error) { return []byte("test-only passphrase"), nil }
	var paths []string
	for _, id := range []string{"one", "two"} {
		receiver, err := age.GenerateX25519Identity()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, id+".pub")
		if err := os.WriteFile(path, []byte(receiver.Recipient().String()), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		t.Cleanup(func() {
			file, err := os.Open(encrypted)
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			var restored bytes.Buffer
			if err := sharing.Decrypt(&restored, file, receiver); err != nil || !bytes.Equal(restored.Bytes(), message) {
				t.Errorf("recipient failed: %v", err)
			}
		})
	}
	ctx := context.Background()
	if err := runSharing(ctx, "share-encrypt", []string{"-in", input, "-out", encrypted, "-to", paths[0], "-to", paths[1]}, prompt); err != nil {
		t.Fatal(err)
	}
}

func TestSharingProtectedIdentityRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.age")
	prompt := func(string) ([]byte, error) { return []byte("test-only passphrase"), nil }
	if err := newSharingIdentity(context.Background(), path, prompt); err != nil {
		t.Fatal(err)
	}
	identity, err := openSharingIdentity(path, prompt)
	if err != nil || identity == nil {
		t.Fatalf("protected identity: %v", err)
	}
}
