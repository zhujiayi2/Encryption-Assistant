// Package policy loads controls managed by the local system administrator.
package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type Policy struct {
	RequireProtectedKeys  bool `json:"require_protected_keys"`
	RequirePaddedEnvelope bool `json:"require_padded_envelope"`
	DisableUpdates        bool `json:"disable_updates"`

	// RetiredSharingRecipient is accepted so policy files written for v0.2.x
	// still load. Recipient sharing was removed in v0.3.0 and it has no effect.
	RetiredSharingRecipient string `json:"required_sharing_recipient"`
}

func Load() (Policy, error) {
	path, err := systemPath()
	if err != nil {
		return Policy{}, err
	}
	parent, err := os.Open(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return Policy{}, nil
	}
	if err != nil {
		return Policy{}, err
	}
	defer parent.Close()
	dir, err := parent.Stat()
	if err != nil {
		return Policy{}, err
	}
	if !dir.IsDir() || !trusted(parent, dir) {
		return Policy{}, errors.New("policy directory must be administrator-managed")
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Policy{}, nil
	}
	if err != nil {
		return Policy{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Policy{}, err
	}
	if !info.Mode().IsRegular() || !trusted(file, info) {
		return Policy{}, errors.New("policy must be a regular, administrator-managed file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil {
		return Policy{}, err
	}
	if len(data) > 16384 {
		return Policy{}, errors.New("policy exceeds 16384 bytes")
	}
	return parse(data)
}

func parse(data []byte) (Policy, error) {
	var result Policy
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return result, errors.New("policy must be a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, errors.New("unexpected data after policy")
	}
	return result, nil
}
