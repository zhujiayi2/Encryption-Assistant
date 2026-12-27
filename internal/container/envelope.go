package container

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
)

const (
	envelopeSaltSize  = 32
	wrappedHeaderSize = KeySize + headerSize + tagSize
	envelopeSize      = envelopeSaltSize + wrappedHeaderSize + sha256.Size
	payloadDomain     = "EAF5FILE"
)

var ErrEnvelopeKey = errors.New("incorrect key or unsupported encrypted file")

func encryptEnvelope(dst io.Writer, src io.Reader, size uint64, recoveryKey Key) error {
	defer clear(recoveryKey[:])
	var envelope [envelopeSize]byte
	rand.Read(envelope[:envelopeSaltSize])
	var secret [KeySize + headerSize]byte
	defer clear(secret[:])
	rand.Read(secret[:KeySize])
	header := (*[headerSize]byte)(secret[KeySize:])
	copy(header[:8], payloadDomain)
	rand.Read(header[8:24])
	binary.LittleEndian.PutUint64(header[24:], size)

	protector, err := envelopeProtector(recoveryKey, envelope[:envelopeSaltSize])
	if err != nil {
		return err
	}
	var nonce [12]byte // The wrapping key is derived with a fresh 256-bit salt.
	protector.Seal(envelope[:envelopeSaltSize], nonce[:], secret[:], envelope[:envelopeSaltSize])
	committed := envelope[:envelopeSize-sha256.Size]
	dataKey := Key(secret[:KeySize])
	defer clear(dataKey[:])
	tag, err := envelopeTag(dataKey, committed)
	if err != nil {
		return err
	}
	defer clear(tag)
	copy(envelope[len(committed):], tag)
	payloadKey, err := envelopePayloadKey(dataKey, tag)
	if err != nil {
		return err
	}
	defer clear(payloadKey[:])
	if n, err := dst.Write(envelope[:]); err != nil {
		return err
	} else if n != len(envelope) {
		return io.ErrShortWrite
	}
	return process(dst, src, *header, size, payloadKey, true)
}

// DecryptWithName returns a basename only after authenticating the entire file.
// Callers must stage plaintext until the function succeeds.
func DecryptWithName(dst io.Writer, src io.Reader, recoveryKey Key) (string, error) {
	defer clear(recoveryKey[:])
	var envelope [envelopeSize]byte
	if _, err := io.ReadFull(src, envelope[:]); err != nil {
		return "", ErrInvalid
	}
	salt := envelope[:envelopeSaltSize]
	protector, err := envelopeProtector(recoveryKey, salt)
	if err != nil {
		return "", err
	}
	var nonce [12]byte
	var secret [KeySize + headerSize]byte
	defer clear(secret[:])
	committed := envelope[:envelopeSize-sha256.Size]
	if _, err := protector.Open(secret[:0], nonce[:], committed[envelopeSaltSize:], salt); err != nil {
		return "", ErrEnvelopeKey
	}
	dataKey := Key(secret[:KeySize])
	defer clear(dataKey[:])
	tag, err := envelopeTag(dataKey, committed)
	if err != nil {
		return "", err
	}
	defer clear(tag)
	if !hmac.Equal(tag, envelope[len(committed):]) {
		return "", ErrInvalid
	}
	header := [headerSize]byte(secret[KeySize:])
	size := binary.LittleEndian.Uint64(header[24:])
	if string(header[:8]) != payloadDomain || size < minPrivateBucket || size > 1<<62 || size&(size-1) != 0 {
		return "", ErrInvalid
	}
	payloadKey, err := envelopePayloadKey(dataKey, tag)
	if err != nil {
		return "", err
	}
	defer clear(payloadKey[:])
	named := &privateOutput{out: dst}
	padded := &paddingOutput{out: named}
	if err := process(padded, src, header, size, payloadKey, false); err != nil {
		return "", err
	}
	if err := padded.finish(); err != nil {
		return "", err
	}
	if len(named.name) == 0 || len(named.name) != cap(named.name) {
		return "", ErrInvalid
	}
	return string(named.name), nil
}

func envelopeProtector(key Key, salt []byte) (cipher.AEAD, error) {
	defer clear(key[:])
	material, err := hkdf.Key(sha256.New, key[:], salt, "EAF5 recovery wrapping key", KeySize)
	defer clear(material)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(material)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func envelopeTag(dataKey Key, header []byte) ([]byte, error) {
	defer clear(dataKey[:])
	material, err := hkdf.Key(sha256.New, dataKey[:], nil, "EAF5 header commitment", KeySize)
	defer clear(material)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, material)
	mac.Write(header)
	return mac.Sum(nil), nil
}

func envelopePayloadKey(dataKey Key, tag []byte) (Key, error) {
	defer clear(dataKey[:])
	material, err := hkdf.Key(sha256.New, dataKey[:], tag, "EAF5 payload key", KeySize)
	defer clear(material)
	if err != nil {
		return Key{}, err
	}
	return Key(material), nil
}
