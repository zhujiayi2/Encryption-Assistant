// Package sharing implements offline multi-recipient sharing with age.
package sharing

import (
	"errors"
	"io"
	"strings"

	"filippo.io/age"
	"filippo.io/age/plugin"
)

const maxRecipients = 32

func Encrypt(dst io.Writer, src io.Reader, recipients []age.Recipient) error {
	if len(recipients) == 0 || len(recipients) > maxRecipients {
		return errors.New("specify between 1 and 32 recipients")
	}
	w, err := age.Encrypt(dst, recipients...)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, src); err != nil {
		return err
	}
	return w.Close()
}

func Decrypt(dst io.Writer, src io.Reader, identity age.Identity) error {
	r, err := age.Decrypt(src, identity)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, r)
	return err
}

func Recipient(text string, hardware bool, ui *plugin.ClientUI) (age.Recipient, error) {
	text = strings.TrimSpace(text)
	if !hardware {
		return age.ParseX25519Recipient(text)
	}
	name, _, err := plugin.ParseRecipient(text)
	if err != nil || name != "yubikey" {
		return nil, errors.New("hardware sharing requires an age-plugin-yubikey recipient")
	}
	return plugin.NewRecipient(text, ui)
}

func HardwareIdentity(text string, ui *plugin.ClientUI) (age.Identity, error) {
	text = strings.TrimSpace(text)
	name, _, err := plugin.ParseIdentity(text)
	if err != nil || name != "yubikey" {
		return nil, errors.New("hardware sharing requires an age-plugin-yubikey identity")
	}
	return plugin.NewIdentity(text, ui)
}
