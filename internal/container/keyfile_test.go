package container

import (
	"bytes"
	"errors"
	"testing"
)

func TestProtectedKey(t *testing.T) {
	key := Key{1, 84, 9}
	const password = "Battery-canoe 42"
	protected, err := ProtectKey(key, []byte(password))
	if err != nil {
		t.Fatal(err)
	}
	other, err := ProtectKey(key, []byte(password))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(protected, other) || bytes.Contains(protected, key[:]) {
		t.Fatal("key was exposed or protection was deterministic")
	}
	prompt := func() ([]byte, error) { return []byte(password), nil }
	decoded, err := LoadKey(bytes.NewReader(protected), prompt)
	if err != nil || decoded != key {
		t.Fatalf("protected key round trip: %v", err)
	}
	_, err = LoadKey(bytes.NewReader(protected), func() ([]byte, error) { return []byte("incorrect password"), nil })
	if !errors.Is(err, ErrInvalidKeyFile) {
		t.Fatalf("wrong password: %v", err)
	}
	protected[len(protected)-1] ^= 1
	_, err = LoadKey(bytes.NewReader(protected), prompt)
	if !errors.Is(err, ErrInvalidKeyFile) {
		t.Fatalf("altered key file: %v", err)
	}
}

func TestKeyFileValidation(t *testing.T) {
	key := Key{5}
	unexpectedPrompt := func() ([]byte, error) { t.Fatal("unexpected passphrase prompt"); return nil, nil }
	decoded, err := LoadKey(bytes.NewReader(key[:]), unexpectedPrompt)
	if err != nil || decoded != key {
		t.Fatalf("raw key: %v", err)
	}
	for _, data := range [][]byte{nil, make([]byte, keyFileSize), make([]byte, keyFileSize+1)} {
		if _, err := LoadKey(bytes.NewReader(data), unexpectedPrompt); !errors.Is(err, ErrInvalidKeyFile) {
			t.Fatalf("accepted malformed key file: %v", err)
		}
	}
	if _, err := ProtectKey(key, []byte("short")); err == nil {
		t.Fatal("accepted short passphrase")
	}
}

func TestPassphraseRules(t *testing.T) {
	for passphrase, ok := range map[string]bool{
		"Abcdef1!":            true,
		"Kopi-O kosong":       true,
		"Hello#World":         true,
		"Ünïcode€x":           true,
		"Abc!":                false, // too short
		"abcdefg!":            false, // no uppercase
		"ABCDEFG!":            false, // no lowercase
		"Abcdefgh":            false, // no special character
		"Abcdefg1":            false, // digits are not special characters
		"Abcdefg h":           false, // spaces are not special characters
		"battery canoe maple": false,
	} {
		err := ValidatePassphrase([]byte(passphrase))
		if (err == nil) != ok {
			t.Errorf("%q: got %v, want ok=%v", passphrase, err, ok)
		}
	}
	if err := ValidatePassphrase([]byte{'A', 'b', '!', 0xff, 'c', 'd', 'e', 'f'}); err == nil {
		t.Error("accepted invalid UTF-8")
	}
	rules := CheckPassphrase([]byte("abc"))
	if len(rules) != 4 || rules[0].Met || rules[1].Met || !rules[2].Met || rules[3].Met {
		t.Errorf("unexpected rule report: %+v", rules)
	}
}

func TestLegacyPassphraseStillUnlocks(t *testing.T) {
	// Keys created before v0.3.0 used a 16-character minimum with no
	// character-class rules. They must keep unlocking.
	key := Key{7}
	aead, err := keyFileCipher([]byte("battery canoe forest maple spill"), make([]byte, keySaltSize))
	if err != nil {
		t.Fatal(err)
	}
	header := make([]byte, keyHeaderSize, keyFileSize)
	copy(header, keyFileMagic)
	protected := aead.Seal(header, header[keyHeaderSize-keyNonceSize:], key[:], header)
	decoded, err := LoadKey(bytes.NewReader(protected), func() ([]byte, error) {
		return []byte("battery canoe forest maple spill"), nil
	})
	if err != nil || decoded != key {
		t.Fatalf("legacy key: %v", err)
	}
}
