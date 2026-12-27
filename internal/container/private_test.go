package container

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestPrivateEnvelope(t *testing.T) {
	key := Key{1}
	for _, item := range []struct{ name, plain string }{
		{"合同.PDF", ""},
		{"Report (Final).docx", strings.Repeat("x", 1024)},
		{"archive.tar", strings.Repeat("content", 150000)},
	} {
		var sealed, restored bytes.Buffer
		if err := EncryptPrivateEnvelope(&sealed, strings.NewReader(item.plain), int64(len(item.plain)), item.name, key); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(sealed.Bytes(), []byte(item.name)) {
			t.Fatal("original name appears in cleartext")
		}
		name, err := DecryptWithName(&restored, bytes.NewReader(sealed.Bytes()), key)
		if err != nil || name != item.name || restored.String() != item.plain {
			t.Fatalf("private envelope round trip %q: %q, %v", item.name, name, err)
		}
		data := sealed.Bytes()
		name, err = DecryptWithName(io.Discard, bytes.NewReader(data[:len(data)-1]), key)
		if !errors.Is(err, ErrInvalid) || name != "" {
			t.Fatalf("truncated ciphertext disclosed name %q (%v)", name, err)
		}
	}
}

func TestPrivateEnvelopeRejectsUnsafeBasenames(t *testing.T) {
	key := Key{1}
	for _, name := range []string{"", ".", "..", "../escape", "/absolute", "null\x00byte"} {
		if err := EncryptPrivateEnvelope(io.Discard, strings.NewReader(""), 0, name, key); !errors.Is(err, ErrInvalid) {
			t.Errorf("allowed unsafe name %q: %v", name, err)
		}
	}

	// Even a well-authenticated payload must not allow restoring outside the
	// destination directory.
	payload := []byte("\x09\x00../escape")
	var sealed bytes.Buffer
	if err := encryptPadded(&sealed, bytes.NewReader(payload), int64(len(payload)), key); err != nil {
		t.Fatal(err)
	}
	name, err := DecryptWithName(io.Discard, &sealed, key)
	if !errors.Is(err, ErrInvalid) || name != "" {
		t.Fatalf("accepted unsafe authenticated name %q: %v", name, err)
	}
}
