package container

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"math/bits"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

const (
	maxNameBytes     = 4096
	minPrivateBucket = 1 << 16
)

// ValidOriginalName accepts a single local path component on this system.
func ValidOriginalName(name string) bool {
	if !validStoredName(name) || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return false
	}
	if runtime.GOOS == "windows" {
		return utf8.ValidString(name) && strings.TrimRight(name, " .") == name &&
			!strings.ContainsAny(name, `<>:"\|?*`) && strings.IndexFunc(name, func(r rune) bool { return r < 32 }) < 0
	}
	return true
}

// Store native Unix filename bytes as well as UTF-8 from Windows. An explicit
// restore path remains usable if the authenticated name is invalid locally.
func validStoredName(name string) bool {
	return len(name) > 0 && len(name) <= maxNameBytes && name != "." && name != ".." &&
		!strings.ContainsAny(name, "/\x00")
}

// EncryptPrivateEnvelope puts the basename and exact length inside a padded,
// authenticated payload. Each file has its own randomly generated data key.
func EncryptPrivateEnvelope(dst io.Writer, src io.Reader, size int64, name string, key Key) error {
	defer clear(key[:])
	if !ValidOriginalName(name) || size < 0 || size > math.MaxInt64-10-int64(len(name)) {
		return ErrInvalid
	}
	var nameLength [2]byte
	binary.LittleEndian.PutUint16(nameLength[:], uint16(len(name)))
	payload := io.MultiReader(bytes.NewReader(nameLength[:]), strings.NewReader(name), src)
	return encryptPadded(dst, payload, size+2+int64(len(name)), key)
}

func privateBucket(length uint64) (uint64, error) {
	if length < 8 || length > 1<<62 {
		return 0, ErrInvalid
	}
	return max(minPrivateBucket, uint64(1)<<bits.Len64(length-1)), nil
}

// privateOutput strips the name from bytes already authenticated by the
// payload reader. The caller receives the name only after complete verification.
type privateOutput struct {
	out    io.Writer
	length [2]byte
	used   int
	name   []byte
}

func (p *privateOutput) Write(data []byte) (int, error) {
	n := len(data)
	if p.used < len(p.length) {
		copied := copy(p.length[p.used:], data)
		p.used += copied
		data = data[copied:]
		if p.used < len(p.length) {
			return n, nil
		}
		want := int(binary.LittleEndian.Uint16(p.length[:]))
		if want == 0 || want > maxNameBytes {
			return 0, ErrInvalid
		}
		p.name = make([]byte, 0, want)
	}
	if len(p.name) < cap(p.name) {
		copied := min(len(data), cap(p.name)-len(p.name))
		p.name = append(p.name, data[:copied]...)
		data = data[copied:]
		if len(p.name) == cap(p.name) && !validStoredName(string(p.name)) {
			return 0, ErrInvalid
		}
	}
	if len(data) != 0 {
		written, err := p.out.Write(data)
		if err != nil {
			return 0, err
		}
		if written != len(data) {
			return 0, io.ErrShortWrite
		}
	}
	return n, nil
}
