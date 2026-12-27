package container

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	keyFileMagic               = "EAFKEY3\n"
	keyMemoryKiB        uint32 = 256 * 1024
	keySaltSize                = 16
	keyNonceSize               = 12
	keyHeaderSize              = len(keyFileMagic) + keySaltSize + keyNonceSize
	keyFileSize                = keyHeaderSize + KeySize + 16
	MinPassphraseLength        = 16
	maxPassphraseBytes         = 1024
)

var ErrInvalidKeyFile = errors.New("the passphrase is incorrect, or this is not a valid key file")

// PassphraseRequirement is one rule a new passphrase must meet.
type PassphraseRequirement struct {
	Label string
	Met   bool
}

// CheckPassphrase reports each rule for a new passphrase and whether it is met.
// Existing protected keys are unlocked with whatever passphrase they were
// created with; these rules apply only when a key is protected.
func CheckPassphrase(passphrase []byte) []PassphraseRequirement {
	var upper, lower, special bool
	for _, r := range string(passphrase) {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsSpace(r) && unicode.IsGraphic(r):
			special = true
		}
	}
	return []PassphraseRequirement{
		{"At least 16 characters", utf8.RuneCount(passphrase) >= MinPassphraseLength},
		{"An uppercase letter (A-Z)", upper},
		{"A lowercase letter (a-z)", lower},
		{"A special character, e.g. ! @ # $ % & *", special},
	}
}

// ValidatePassphrase returns an error naming every rule a new passphrase misses.
func ValidatePassphrase(passphrase []byte) error {
	if len(passphrase) > maxPassphraseBytes {
		return errors.New("the passphrase is too long (maximum 1024 bytes)")
	}
	if !utf8.Valid(passphrase) {
		return errors.New("the passphrase contains unsupported characters")
	}
	var missing []string
	for _, rule := range CheckPassphrase(passphrase) {
		if !rule.Met {
			missing = append(missing, strings.ToLower(rule.Label[:1])+rule.Label[1:])
		}
	}
	if len(missing) > 0 {
		return errors.New("the passphrase still needs: " + strings.Join(missing, "; "))
	}
	return nil
}

// ProtectKey wraps a master key with the current Argon2id parameters.
func ProtectKey(key Key, passphrase []byte) ([]byte, error) {
	defer clear(key[:])
	if err := ValidatePassphrase(passphrase); err != nil {
		return nil, err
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

// LoadKey accepts only current, passphrase-protected key files.
func LoadKey(r io.Reader, prompt func() ([]byte, error)) (Key, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(keyFileSize+1)))
	defer clear(data)
	if err != nil {
		return Key{}, err
	}
	if len(data) != keyFileSize || string(data[:len(keyFileMagic)]) != keyFileMagic {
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
	derived := argon2.IDKey(passphrase, salt, 3, keyMemoryKiB, 4, KeySize)
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
