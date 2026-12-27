package output

import (
	"path/filepath"
	"strings"
)

const encryptedMarker = "-en"

func EncryptedName(base string) string {
	stem, ext := splitName(base)
	return stem + encryptedMarker + ext
}

// DecryptedName suggests an output name only. Authentication uses file contents.
func DecryptedName(base string) string {
	stem, ext := splitName(base)
	if original, found := strings.CutSuffix(stem, encryptedMarker); found && original != "" {
		return original + ext
	}
	return base + ".decrypted"
}

func splitName(base string) (stem, ext string) {
	ext = filepath.Ext(base)
	if ext == base {
		return base, ""
	}
	return strings.TrimSuffix(base, ext), ext
}
