package output

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"path/filepath"
)

// EncryptedName picks a generic office label and a random numeric suffix.
// Only the source extension is visible. Publishing still refuses collisions.
func EncryptedName(extension string) string {
	labels := [...]string{"Memo", "Meeting Notes", "Work Plan", "Project Notes", "Reference Notes"}
	var random [16]byte
	rand.Read(random[:]) // crypto/rand.Read terminates if the system RNG fails.
	label := labels[binary.LittleEndian.Uint64(random[:8])%uint64(len(labels))]
	number := binary.LittleEndian.Uint64(random[8:]) % 10_000_000_000
	return fmt.Sprintf("%s-%010d%s", label, number, extension)
}

// OriginalExtension treats a dotfile without another dot as extensionless.
func OriginalExtension(name string) string {
	base := filepath.Base(name)
	ext := filepath.Ext(base)
	if ext == base {
		return ""
	}
	return ext
}
