# EAF v2 known-answer vector

Generated independently using Python cryptography HKDF and AESGCM. All byte strings below are hex encoded.

- Master key `000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f`

- Salt `101112131415161718191a1b1c1d1e1f`

- Plaintext `456e6372797074696f6e20417373697374616e742045414620763200`

- Chunk key `1fbfcf28040854315e122240a0e47c1f68e177bc519563f28a9cfc10f0cd532b`

- Complete archive `454146454e43320a101112131415161718191a1b1c1d1e1f1c00000000000000e6beae79281bb9edcd5fb6c340198a0ba89b6e9bbea2d6ef7ddb0c9f19588ebac5569c121b1a04a554f54855`

## Protected key file (EAFKEY1)

The fixed-length, 84-byte key-file format is independent of EAF v2 containers.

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

## Envelope preview (EAFENV3)

The preview wraps a random per-file 32-byte data key in a symmetric recovery
slot. Regular EAF v2 encryption remains the default. Layout and review status
are provisional.

- Prefix (28 bytes) · 8 bytes `EAFENV3\n`, then version 1, algorithm suite 1,
  slot type 1, flags (bit 0 indicates padding), and a 16-byte random file salt.
- Wrapped data key (48 bytes) · AES-256-GCM over the data key. Prefix as AAD.
  HKDF-SHA-256 wraps the recovery key using the file salt and info
  `EAF3 recovery wrapping key`. The 12-byte nonce is all zero, scoped to the
  separately derived key for the file.
- Header commitment (32 bytes) · HMAC-SHA-256 over the prefix and wrapped data
  key. HMAC key is HKDF-SHA-256 of the data key, with default salt and info
  `EAF3 header commitment`.
- Payload · An independently parseable EAF v2 stream encrypted with the
  HKDF-SHA-256 result for the data key, header commitment as salt, and info
  `EAF3 payload key`. The authenticated header is therefore tied to the payload.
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
- Complete archive `454146454e56330a01010100000102030405060708090a0b0c0d0e0fa1c4a8841e2a41fc90ef80220f23679d8d6dea68a94b435149ccd661a6e7e57a133062d3d0962dfef8e2472f7eda918b59da002cc04054161a5747919c06d0207b5df779a3209bcbae44779cdd0defde454146454e43320a101112131415161718191a1b1c1d1e1f20000000000000008f24d8a7bc86d7dae52b7734dcce448b4773bea1c566f887186130808bb4e88514a595ac25fa601deb3f15cb6682062a`
