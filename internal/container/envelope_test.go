package container

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestEnvelopeRoundTripAndTamper(t *testing.T) {
	key := Key{17}
	plain := bytes.Repeat([]byte("encrypted\x00"), ChunkSize/4)
	var encoded, decoded bytes.Buffer
	if err := EncryptEnvelope(&encoded, bytes.NewReader(plain), int64(len(plain)), key); err != nil {
		t.Fatal(err)
	}
	valid := encoded.Bytes()
	for _, index := range []int{0, 8, 9, 10, 11, 12, envelopePrefixSize, envelopeSize - 1, envelopeSize, len(valid) - 1} {
		corrupt := bytes.Clone(valid)
		corrupt[index] ^= 0x01
		if err := Verify(bytes.NewReader(corrupt), key); err == nil {
			t.Fatalf("accepted corruption at byte %d", index)
		}
	}
	if err := Decrypt(io.Discard, bytes.NewReader(valid), Key{3}); !errors.Is(err, ErrEnvelopeKey) {
		t.Fatalf("wrong key: %v", err)
	}
	if err := Decrypt(&decoded, bytes.NewReader(valid), key); err != nil || !bytes.Equal(plain, decoded.Bytes()) {
		t.Fatalf("envelope round trip: %v", err)
	}
}

func TestEnvelopeRejectsPayloadSplicing(t *testing.T) {
	key := Key{6}
	var first, second bytes.Buffer
	for _, dst := range []*bytes.Buffer{&first, &second} {
		if err := EncryptEnvelope(dst, bytes.NewBufferString("payload"), 7, key); err != nil {
			t.Fatal(err)
		}
	}
	spliced := append(bytes.Clone(first.Bytes()[:envelopeSize]), second.Bytes()[envelopeSize:]...)
	if err := Verify(bytes.NewReader(spliced), key); !errors.Is(err, ErrInvalid) {
		t.Fatalf("payload splicing: %v", err)
	}
}

func TestPaddedEnvelope(t *testing.T) {
	key := Key{1}
	for _, size := range []int{0, 1, 127, 10005, ChunkSize + 31} {
		plain := bytes.Repeat([]byte{25}, size)
		var encrypted, restored bytes.Buffer
		if err := EncryptPaddedEnvelope(&encrypted, bytes.NewReader(plain), int64(size), key); err != nil {
			t.Fatal(err)
		}
		bucket, _ := padBucket(uint64(size) + 8)
		if got := encrypted.Bytes()[11]; got != paddedEnvelope {
			t.Fatalf("flags: %d", got)
		}
		if got := binary.LittleEndian.Uint64(encrypted.Bytes()[envelopeSize+24:]); got != bucket {
			t.Fatalf("visible length: %d, want padded length %d", got, bucket)
		}
		if err := Decrypt(&restored, bytes.NewReader(encrypted.Bytes()), key); err != nil || !bytes.Equal(restored.Bytes(), plain) {
			t.Fatalf("padded round trip size %d: %v", size, err)
		}
	}
	if err := EncryptPaddedEnvelope(io.Discard, bytes.NewBufferString("longer"), 0, key); err == nil {
		t.Fatal("accepted trailing source bytes")
	}
}
