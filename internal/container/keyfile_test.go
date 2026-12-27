package container

import (
	"bytes"
	"errors"
	"testing"
)

func TestProtectedKey(t *testing.T) {
	key := Key{1, 84, 9}
	const password = "Abcdefghij1!"
	protected, err := ProtectKey(key, []byte(password))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(protected, []byte(keyFileMagic)) {
		t.Fatal("new key does not use the current Argon2id profile")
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

	for _, data := range [][]byte{nil, key[:], make([]byte, keyFileSize), make([]byte, keyFileSize+1)} {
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
		"Abcdefghij1!":          true,  // exactly 12
		"Abcdefghi1!":           false, // 11
		"Abcdef1! More Words":   true,
		"Kopi-O kosong Example": true,
		"Hello#World-example":   true,
		"Ünïcode€x More Words":  true,
		"Abc!":                  false, // too short
		"abcdefg!":              false, // no uppercase
		"ABCDEFG!":              false, // no lowercase
		"Abcdefgh":              false, // no special character
		"Abcdefg1":              false, // digits are not special characters
		"Abcdefg h":             false, // spaces are not special characters
		"battery canoe maple":   false,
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

func TestRejectPreviousKeyVersions(t *testing.T) {
	for _, magic := range []string{"EAFKEY1\n", "EAFKEY2\n"} {
		previous := make([]byte, keyFileSize)
		copy(previous, magic)
		_, err := LoadKey(bytes.NewReader(previous), func() ([]byte, error) {
			t.Fatal("an older key must be rejected before prompting")
			return nil, nil
		})
		if !errors.Is(err, ErrInvalidKeyFile) {
			t.Fatalf("%q: %v", magic, err)
		}
	}
}
