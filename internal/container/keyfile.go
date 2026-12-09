package container

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	keyFileMagic       = "EAFKEY1\n"
	keySaltSize        = 16
	keyNonceSize       = 12
	keyHeaderSize      = len(keyFileMagic) + keySaltSize + keyNonceSize
	keyFileSize        = keyHeaderSize + KeySize + 16
	minPassphraseRunes = 16
	maxPassphraseBytes = 1024
)

var ErrInvalidKeyFile = errors.New("invalid key file or incorrect passphrase")

// ProtectKey wraps a master key without changing the EAF v2 container format.
func ProtectKey(key Key, passphrase []byte) ([]byte, error) {
	defer clear(key[:])
	if len(passphrase) > maxPassphraseBytes || !utf8.Valid(passphrase) || utf8.RuneCount(passphrase) < minPassphraseRunes {
		return nil, errors.New("passphrase must be valid UTF-8, contain at least 16 characters, and be at most 1024 bytes")
	}
	header := make([]byte, keyHeaderSize, keyFileSize)
	copy(header, keyFileMagic)
	if _, err := rand.Read(header[len(keyFileMagic):]); err != nil {
		return nil, err
	}
	aead, err := keyFileCipher(passphrase, header[len(keyFileMagic):len(keyFileMagic)+keySaltSize])
	if err != nil {
		return nil, err
	}
	return aead.Seal(header, header[keyHeaderSize-keyNonceSize:], key[:], header), nil
}

// LoadKey accepts legacy raw keys or prompts for a passphrase after validating
// the fixed-size protected key envelope.
func LoadKey(r io.Reader, prompt func() ([]byte, error)) (Key, error) {
	return LoadKeyRequiringProtection(r, prompt, false)
}

func LoadKeyRequiringProtection(r io.Reader, prompt func() ([]byte, error), required bool) (Key, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(keyFileSize+1)))
	defer clear(data)
	if err != nil {
		return Key{}, err
	}
	if len(data) == KeySize {
		if required {
			return Key{}, errors.New("local policy requires a passphrase-protected key file")
		}
		return Key(data), nil
	}
	if len(data) != keyFileSize || !bytes.HasPrefix(data, []byte(keyFileMagic)) {
		return Key{}, ErrInvalidKeyFile
	}
	passphrase, err := prompt()
	defer clear(passphrase)
	if err != nil {
		return Key{}, err
	}
	if len(passphrase) == 0 || len(passphrase) > maxPassphraseBytes {
		return Key{}, ErrInvalidKeyFile
	}
	aead, err := keyFileCipher(passphrase, data[len(keyFileMagic):len(keyFileMagic)+keySaltSize])
	if err != nil {
		return Key{}, err
	}
	var key Key
	if _, err := aead.Open(key[:0], data[keyHeaderSize-keyNonceSize:keyHeaderSize], data[keyHeaderSize:], data[:keyHeaderSize]); err != nil {
		clear(key[:])
		return Key{}, ErrInvalidKeyFile
	}
	return key, nil
}

func keyFileCipher(passphrase, salt []byte) (cipher.AEAD, error) {
	derived := argon2.IDKey(passphrase, salt, 3, 64*1024, 4, KeySize)
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
