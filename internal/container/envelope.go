package container

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
)

const envelopeMagic = "EAFENV4\n"

const (
	envelopeVersion    = 1
	envelopeSuite      = 1
	recoverySlot       = 1
	envelopePrefixSize = 28
	wrappedKeySize     = KeySize + 16
	envelopeSize       = envelopePrefixSize + wrappedKeySize + sha256.Size
)

var ErrEnvelopeKey = errors.New("could not unlock EAF envelope with this key")

// EncryptEnvelope creates a file-specific data key and wraps it in a recovery
// slot. The envelope is authenticated before reading or decrypting its payload.
func EncryptEnvelope(dst io.Writer, src io.Reader, size int64, recoveryKey Key) error {
	return encryptEnvelope(dst, src, size, recoveryKey, 0)
}

func encryptEnvelope(dst io.Writer, src io.Reader, size int64, recoveryKey Key, flags byte) error {
	defer clear(recoveryKey[:])
	if size < 0 {
		return errors.New("invalid input size")
	}
	var header [envelopeSize]byte
	copy(header[:8], envelopeMagic)
	header[8], header[9], header[10], header[11] = envelopeVersion, envelopeSuite, recoverySlot, flags
	if _, err := rand.Read(header[12:envelopePrefixSize]); err != nil {
		return err
	}
	dataKey, err := NewKey()
	defer clear(dataKey[:])
	if err != nil {
		return err
	}
	protector, err := envelopeProtector(recoveryKey, header[12:envelopePrefixSize])
	if err != nil {
		return err
	}
	var nonce [12]byte // The wrapping key is derived with a fresh file salt.
	protector.Seal(header[:envelopePrefixSize], nonce[:], dataKey[:], header[:envelopePrefixSize])
	tag, err := envelopeTag(dataKey, header[:envelopeSize-sha256.Size])
	defer clear(tag)
	if err != nil {
		return err
	}
	copy(header[envelopeSize-sha256.Size:], tag)
	payloadKey, err := envelopePayloadKey(dataKey, tag)
	defer clear(payloadKey[:])
	if err != nil {
		return err
	}
	if _, err := dst.Write(header[:]); err != nil {
		return err
	}
	return Encrypt(dst, src, size, payloadKey)
}

func decryptEnvelope(dst io.Writer, src io.Reader, prefix []byte, recoveryKey Key) error {
	defer clear(recoveryKey[:])
	var header [envelopeSize]byte
	copy(header[:8], prefix)
	if _, err := io.ReadFull(src, header[8:]); err != nil {
		return ErrInvalid
	}
	if header[8] != envelopeVersion || header[9] != envelopeSuite || header[10] != recoverySlot || header[11]&^paddedEnvelope != 0 {
		return ErrInvalid
	}
	protector, err := envelopeProtector(recoveryKey, header[12:envelopePrefixSize])
	if err != nil {
		return err
	}
	var nonce [12]byte
	var dataKey Key
	defer clear(dataKey[:])
	if _, err := protector.Open(dataKey[:0], nonce[:], header[envelopePrefixSize:envelopePrefixSize+wrappedKeySize], header[:envelopePrefixSize]); err != nil {
		return ErrEnvelopeKey
	}
	tag, err := envelopeTag(dataKey, header[:envelopeSize-sha256.Size])
	defer clear(tag)
	if err != nil {
		return err
	}
	if !hmac.Equal(tag, header[envelopeSize-sha256.Size:]) {
		return ErrInvalid
	}
	payloadKey, err := envelopePayloadKey(dataKey, tag)
	defer clear(payloadKey[:])
	if err != nil {
		return err
	}
	var payloadHeader [headerSize]byte
	if _, err := io.ReadFull(src, payloadHeader[:]); err != nil {
		return ErrInvalid
	}
	if header[11] == paddedEnvelope {
		padded := &paddingOutput{out: dst}
		if err := decryptPayload(padded, src, payloadHeader, payloadKey); err != nil {
			return err
		}
		return padded.finish()
	}
	return decryptPayload(dst, src, payloadHeader, payloadKey)
}

func envelopeProtector(key Key, salt []byte) (cipher.AEAD, error) {
	defer clear(key[:])
	material, err := hkdf.Key(sha256.New, key[:], salt, "EAF4 recovery wrapping key", KeySize)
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
	material, err := hkdf.Key(sha256.New, dataKey[:], nil, "EAF4 header commitment", KeySize)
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
	material, err := hkdf.Key(sha256.New, dataKey[:], tag, "EAF4 payload key", KeySize)
	defer clear(material)
	if err != nil {
		return Key{}, err
	}
	return Key(material), nil
}
