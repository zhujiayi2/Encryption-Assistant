package container

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestEnvelopeRejectsTampering(t *testing.T) {
	key := Key{1}
	plain := strings.Repeat("content", ChunkSize/4)
	var first, second bytes.Buffer
	for _, output := range []*bytes.Buffer{&first, &second} {
		if err := EncryptPrivateEnvelope(output, strings.NewReader(plain), int64(len(plain)), "sample.pdf", key); err != nil {
			t.Fatal(err)
		}
	}
	if bytes.Equal(first.Bytes(), second.Bytes()) || bytes.Contains(first.Bytes(), []byte(payloadDomain)) {
		t.Fatal("ciphertext is deterministic or includes a cleartext format identifier")
	}
	corrupt := func(offset int) []byte {
		data := bytes.Clone(first.Bytes())
		data[offset] ^= 1
		return data
	}
	for name, data := range map[string][]byte{
		"salt":            corrupt(0),
		"wrapped header":  corrupt(envelopeSaltSize),
		"commitment":      corrupt(envelopeSize - 1),
		"first chunk":     corrupt(envelopeSize),
		"last chunk":      corrupt(first.Len() - 1),
		"extra data":      append(bytes.Clone(first.Bytes()), 0),
		"spliced payload": append(bytes.Clone(first.Bytes()[:envelopeSize]), second.Bytes()[envelopeSize:]...),
	} {
		if err := Verify(bytes.NewReader(data), key); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrEnvelopeKey) {
			t.Errorf("%s: unexpected verification result %v", name, err)
		}
	}
	if err := Verify(bytes.NewReader(first.Bytes()), Key{2}); !errors.Is(err, ErrEnvelopeKey) {
		t.Fatalf("wrong key: %v", err)
	}
}
