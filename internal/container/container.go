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
	magic      = "EAFENC3\n"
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

func Encrypt(dst io.Writer, src io.Reader, size int64, key Key) error {
	if size < 0 {
		return errors.New("invalid input size")
	}
	var header [headerSize]byte
	copy(header[:8], magic)
	if _, err := rand.Read(header[8:24]); err != nil {
		return err
	}
	binary.LittleEndian.PutUint64(header[24:], uint64(size))
	if _, err := dst.Write(header[:]); err != nil {
		return err
	}
	return process(dst, src, header, uint64(size), key, true)
}

// Decrypt writes authenticated chunks to dst. Callers must stage dst and expose
// it only after success, since a later chunk or trailing data may be invalid.
func Decrypt(dst io.Writer, src io.Reader, key Key) error {
	defer clear(key[:])
	var header [headerSize]byte
	if _, err := io.ReadFull(src, header[:8]); err != nil {
		return ErrInvalid
	}
	switch string(header[:8]) {
	case envelopeMagic:
		return decryptEnvelope(dst, src, header[:8], key)
	case magic:
		if _, err := io.ReadFull(src, header[8:]); err != nil {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return decryptPayload(dst, src, header, key)
}

func decryptPayload(dst io.Writer, src io.Reader, header [headerSize]byte, key Key) error {
	defer clear(key[:])
	if string(header[:8]) != magic {
		return ErrInvalid
	}
	size := binary.LittleEndian.Uint64(header[24:])
	if size > uint64(1<<63-1) {
		return ErrInvalid
	}
	return process(dst, src, header, size, key, false)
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
		chunkKey, err := hkdf.Expand(sha256.New, root, "EAF3 AES-256-GCM"+string(aad[headerSize:]), KeySize)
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
		if _, err := dst.Write(record); err != nil {
			return err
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
