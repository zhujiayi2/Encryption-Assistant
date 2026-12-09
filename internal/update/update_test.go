package update

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdateTrustAndContent(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	file := []byte("candidate bytes")
	digest := sha256.Sum256(file)
	artifact := Artifact{"encryption-assistant-0.3.0-linux-x86_64.zip", hex.EncodeToString(digest[:]), int64(len(file))}
	metadata := Manifest{"0.3.0", now.Add(time.Hour), map[string]Artifact{"linux-x86_64": artifact}}
	data, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(private, data)
	offer, err := verify(data, signature, public, "0.2.2", "linux-x86_64", now)
	if err != nil || offer.Artifact != artifact {
		t.Fatalf("could not verify update: %v", err)
	}
	if err := copyVerified(io.Discard, bytes.NewReader(file), artifact); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{[]byte("modified"), append(bytes.Clone(file), 1)} {
		if err := copyVerified(io.Discard, bytes.NewReader(invalid), artifact); err == nil {
			t.Fatal("accepted invalid file")
		}
	}
	if _, err := verify(data, signature, public, "0.3.1", "linux-x86_64", now); !errors.Is(err, ErrCurrent) {
		t.Fatalf("downgrade: %v", err)
	}
	if _, err := verify(data, signature, public, "0.2.2", "linux-x86_64", now.Add(2*time.Hour)); err == nil {
		t.Fatal("accepted expired update")
	}
	data[0] ^= 1
	if _, err := verify(data, signature, public, "0.2.2", "linux-x86_64", now); err == nil {
		t.Fatal("accepted tampered manifest")
	}
}

func TestInstallOnlyKnownEntries(t *testing.T) {
	root := t.TempDir()
	var encoded bytes.Buffer
	writer := zip.NewWriter(&encoded)
	for name, body := range map[string]string{"encryption-assistant": "binary bytes", "../escape": "untrusted extra"} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(encoded.Bytes()), int64(encoded.Len()))
	if err != nil {
		t.Fatal(err)
	}
	destination, err := installVerifiedArchive(t.Context(), root, "linux-x86_64", "0.3.0", archive)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(destination, "encryption-assistant"))
	if err != nil || string(data) != "binary bytes" {
		t.Fatalf("incorrect install: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "escape")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected archive entry extracted: %v", err)
	}
	if _, err := installVerifiedArchive(t.Context(), root, "linux-x86_64", "0.3.0", archive); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing version was replaced: %v", err)
	}
}
