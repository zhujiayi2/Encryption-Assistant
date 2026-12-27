# EAF v3 known-answer vector

Generated independently using Python cryptography HKDF and AESGCM. All byte strings below are hex encoded.

- Master key `000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f`

- Salt `101112131415161718191a1b1c1d1e1f`

- Plaintext `456e6372797074696f6e20417373697374616e742045414620763300`

- Chunk key `93d433428d6ed84390a2c2ac07f47eacb2baa48ae67ad537b82a126afbc7bc3d`

- Complete archive `454146454e43330a101112131415161718191a1b1c1d1e1f1c0000000000000031aeeae4878953d23ab80cef00126e3cd72b9d340cc731ff75ad33ba0b369664222fd8c75a78225f7ed9cacd`

## Protected key file (EAFKEY1)

The fixed-length, 84-byte key-file format is independent of EAF v3 containers.

| Field | Size | Contents |
|---|---:|---|
| Magic | 8 | ASCII `EAFKEY1\n` |
| Salt | 16 | Random |
| Nonce | 12 | Random |
| Wrapped key | 48 | 32-byte raw master key encrypted by AES-256-GCM, followed by the 16-byte tag |

The entire 36-byte header is GCM additional authenticated data.
The wrapping key is the 32-byte output of Argon2id v19 with the exact UTF-8
passphrase bytes, the header salt, 64 MiB memory, three iterations and four
lanes. Parameters are fixed by the magic. No Unicode normalization is applied.

## Envelope preview (EAFENV4)

The preview wraps a random per-file 32-byte data key in a symmetric recovery
slot. Regular EAF v3 encryption remains the default. Layout and review status
are provisional.

- Prefix (28 bytes) · 8 bytes `EAFENV4\n`, then version 1, algorithm suite 1,
  slot type 1, flags (bit 0 indicates padding), and a 16-byte random file salt.
- Wrapped data key (48 bytes) · AES-256-GCM over the data key. Prefix as AAD.
  HKDF-SHA-256 wraps the recovery key using the file salt and info
  `EAF4 recovery wrapping key`. The 12-byte nonce is all zero, scoped to the
  separately derived key for the file.
- Header commitment (32 bytes) · HMAC-SHA-256 over the prefix and wrapped data
  key. HMAC key is HKDF-SHA-256 of the data key, with default salt and info
  `EAF4 header commitment`.
- Payload · An independently parseable EAF v3 stream encrypted with the
  HKDF-SHA-256 result for the data key, header commitment as salt, and info
  `EAF4 payload key`. The authenticated header is therefore tied to the payload.
  Without padding, exact plaintext length remains visible in the inner header.
  With padding, plaintext consists of the original length as eight little-endian
  bytes, followed by file bytes and zero padding. The payload length is rounded
  with PADME: for integer input length `L` (including the eight-byte length),
  let `E = floor(log2 L)`, `S = floor(log2 E)+1`, then round up to a multiple of
  `2^max(0, E-S)`. The decoder requires zero padding and the canonical bucket.

### Envelope known-answer vector

Generated independently using Python cryptography HKDF and AESGCM plus Python HMAC. Values are hexadecimal.

- Recovery key `000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f`
- Data key `202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f`
- Envelope salt `000102030405060708090a0b0c0d0e0f`
- Inner salt `101112131415161718191a1b1c1d1e1f`
- Plaintext `696e646570656e64656e7420656e76656c6f7065207465737420766563746f72`
- Complete archive `454146454e56340a01010100000102030405060708090a0b0c0d0e0facff32ab899a4fa52dccadf70a3ed30225b064e94a0fc1348ced7c6547ddb8d6f0aa134bd2b2ae357facd3a2734faba3b94d47f0f86d43ce7e0bb37e2eb916c78512e6c0fad3bf76475ac5f5d8ca1e0f454146454e43330a101112131415161718191a1b1c1d1e1f200000000000000005d452270fc428cafeca95d448df6f8ab4caf98e082ea02fdc84df35328e2f0ff4d3595a1270476e7bd4403d8fabbd01`
