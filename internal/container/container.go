// Package container implements the EAF encrypted file format.
package container

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	KeySize    = 32
	ChunkSize  = 1 << 20
	headerSize = 32
	tagSize    = 16
)

type Key [KeySize]byte

var ErrInvalid = errors.New("invalid EAF file or incorrect key")

func NewKey() (Key, error) {
	var key Key
	_, err := rand.Read(key[:])
	return key, err
}

func requireEOF(r io.Reader) error {
	var extra [1]byte
	_, err := io.ReadFull(r, extra[:])
	if err == io.EOF {
		return nil
	}
	if err == nil {
		return errors.New("unexpected trailing data")
	}
	return err
}

// Decrypt writes authenticated chunks to dst. Callers must stage dst and expose
// it only after success, since a later chunk or trailing data may be invalid.
func Decrypt(dst io.Writer, src io.Reader, key Key) error {
	_, err := DecryptWithName(dst, src, key)
	return err
}

// Verify authenticates the complete container without writing plaintext.
func Verify(src io.Reader, key Key) error {
	return Decrypt(io.Discard, src, key)
}

// Each chunk gets its own AES key. The file salt separates files and the
// chunk index separates keys and nonces within the file.
func process(dst io.Writer, src io.Reader, header [headerSize]byte, size uint64, key Key, encrypt bool) error {
	defer clear(key[:])
	root, err := hkdf.Extract(sha256.New, key[:], header[8:24])
	if err != nil {
		return err
	}
	defer clear(root)
	buffer := make([]byte, min(size, ChunkSize)+tagSize)
	defer clear(buffer)
	var aad [headerSize + 8]byte
	copy(aad[:], header[:])
	var nonce [12]byte
	for index := uint64(0); ; index++ {
		binary.LittleEndian.PutUint64(aad[headerSize:], index)
		binary.LittleEndian.PutUint64(nonce[4:], index)
		chunkKey, err := hkdf.Expand(sha256.New, root, "EAF5 AES-256-GCM"+string(aad[headerSize:]), KeySize)
		if err != nil {
			return err
		}
		block, err := aes.NewCipher(chunkKey)
		clear(chunkKey)
		if err != nil {
			return err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return err
		}
		length := min(size, ChunkSize)
		record := buffer[:length+tagSize]
		if encrypt {
			if _, err := io.ReadFull(src, record[:length]); err != nil {
				return fmt.Errorf("read input: %w", err)
			}
			record = aead.Seal(record[:0], nonce[:], record[:length], aad[:])
		} else {
			if _, err := io.ReadFull(src, record); err != nil {
				return ErrInvalid
			}
			record, err = aead.Open(record[:0], nonce[:], record, aad[:])
			if err != nil {
				return ErrInvalid
			}
		}
		if n, err := dst.Write(record); err != nil {
			return err
		} else if n != len(record) {
			return io.ErrShortWrite
		}
		size -= length
		if size == 0 {
			break
		}
	}
	if err := requireEOF(src); err != nil {
		if encrypt {
			return fmt.Errorf("input size changed: %w", err)
		}
		return ErrInvalid
	}
	return nil
}
