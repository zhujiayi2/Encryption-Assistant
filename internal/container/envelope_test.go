package container

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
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

func TestEnvelopeKnownAnswer(t *testing.T) {
	encoded, err := hex.DecodeString("454146454e56340a01010100000102030405060708090a0b0c0d0e0facff32ab899a4fa52dccadf70a3ed30225b064e94a0fc1348ced7c6547ddb8d6f0aa134bd2b2ae357facd3a2734faba3b94d47f0f86d43ce7e0bb37e2eb916c78512e6c0fad3bf76475ac5f5d8ca1e0f454146454e43330a101112131415161718191a1b1c1d1e1f200000000000000005d452270fc428cafeca95d448df6f8ab4caf98e082ea02fdc84df35328e2f0ff4d3595a1270476e7bd4403d8fabbd01")
	if err != nil {
		t.Fatal(err)
	}
	var key Key
	for i := range key {
		key[i] = byte(i)
	}
	var restored bytes.Buffer
	if err := Decrypt(&restored, bytes.NewReader(encoded), key); err != nil || restored.String() != "independent envelope test vector" {
		t.Fatalf("envelope known answer: %v", err)
	}
}

func TestRejectPreviousEnvelope(t *testing.T) {
	// Complete authenticated ciphertext from the previous format.
	encoded, err := hex.DecodeString("454146454e56330a01010100000102030405060708090a0b0c0d0e0fa1c4a8841e2a41fc90ef80220f23679d8d6dea68a94b435149ccd661a6e7e57a133062d3d0962dfef8e2472f7eda918b59da002cc04054161a5747919c06d0207b5df779a3209bcbae44779cdd0defde454146454e43320a101112131415161718191a1b1c1d1e1f20000000000000008f24d8a7bc86d7dae52b7734dcce448b4773bea1c566f887186130808bb4e88514a595ac25fa601deb3f15cb6682062a")
	if err != nil {
		t.Fatal(err)
	}
	var key Key
	for i := range key {
		key[i] = byte(i)
	}
	var restored bytes.Buffer
	if err := Decrypt(&restored, bytes.NewReader(encoded), key); !errors.Is(err, ErrInvalid) || restored.Len() != 0 {
		t.Fatalf("legacy ciphertext produced %d plaintext bytes, error: %v", restored.Len(), err)
	}
}
