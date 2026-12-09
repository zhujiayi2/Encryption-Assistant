package container

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/bits"
)

const paddedEnvelope = 1

// EncryptPaddedEnvelope encrypts the exact length and rounds the payload size
// to a PADME bucket. The outer file still reveals the padded size.
func EncryptPaddedEnvelope(dst io.Writer, src io.Reader, size int64, key Key) error {
	defer clear(key[:])
	if size < 0 || size > math.MaxInt64-8 {
		return errors.New("invalid padded input size")
	}
	bucket, err := padBucket(uint64(size) + 8)
	if err != nil {
		return err
	}
	var length [8]byte
	binary.LittleEndian.PutUint64(length[:], uint64(size))
	payload := io.MultiReader(bytes.NewReader(length[:]), io.LimitReader(src, size),
		io.LimitReader(zeroStream{}, int64(bucket)-size-8))
	if err := encryptEnvelope(dst, payload, int64(bucket), key, paddedEnvelope); err != nil {
		return err
	}
	return requireEOF(src)
}

func padBucket(length uint64) (uint64, error) {
	if length < 8 || length > math.MaxInt64 {
		return 0, ErrInvalid
	}
	exponent := bits.Len64(length) - 1
	shift := max(0, exponent-bits.Len(uint(exponent)))
	mask := (uint64(1) << shift) - 1
	padded := (length + mask) &^ mask
	if padded > math.MaxInt64 {
		return 0, ErrInvalid
	}
	return padded, nil
}

type zeroStream struct{}

func (zeroStream) Read(data []byte) (int, error) {
	clear(data)
	return len(data), nil
}

type paddingOutput struct {
	out    io.Writer
	length [8]byte
	used   int
	total  uint64
	remain uint64
}

func (p *paddingOutput) Write(data []byte) (int, error) {
	n := len(data)
	if p.used < len(p.length) {
		read := copy(p.length[p.used:], data)
		p.used += read
		data = data[read:]
		if p.used == len(p.length) {
			p.remain = binary.LittleEndian.Uint64(p.length[:])
			if p.remain > math.MaxInt64-8 {
				return 0, ErrInvalid
			}
		}
	}
	size := min(uint64(len(data)), p.remain)
	p.remain -= size
	p.total += uint64(n)
	for _, b := range data[size:] {
		if b != 0 {
			return 0, ErrInvalid
		}
	}
	if size > 0 {
		written, err := p.out.Write(data[:size])
		if err != nil {
			return 0, err
		}
		if uint64(written) != size {
			return 0, io.ErrShortWrite
		}
	}
	return n, nil
}

func (p *paddingOutput) finish() error {
	if p.used != len(p.length) || p.remain != 0 {
		return ErrInvalid
	}
	expected, err := padBucket(binary.LittleEndian.Uint64(p.length[:]) + 8)
	if err != nil || p.total != expected {
		return ErrInvalid
	}
	return nil
}
