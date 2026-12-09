package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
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
