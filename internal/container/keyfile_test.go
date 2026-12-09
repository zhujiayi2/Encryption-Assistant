package container

import (
	"bytes"
	"errors"
	"testing"
)

func TestProtectedKey(t *testing.T) {
	key := Key{1, 84, 9}
	const password = "battery canoe forest maple spill"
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
