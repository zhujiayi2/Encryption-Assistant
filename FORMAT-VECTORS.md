# v0.5.0 file formats

## Protected key file

The only accepted key file is 84 bytes long. It contains the eight-byte identifier `EAFKEY3\n`, a 16-byte random salt, a 12-byte random nonce, and the 48-byte AES-256-GCM encryption of the 32-byte master key. AES-GCM authenticates the entire 36-byte header. Argon2id v19 derives the wrapping key from the exact UTF-8 passphrase bytes using the header salt, 256 MiB of memory, three iterations and four lanes.

## Encrypted file

All integers are unsigned and little-endian. The outer header is 144 bytes:

| Bytes | Contents |
| --- | --- |
| 32 | Random envelope salt |
| 80 | AES-256-GCM ciphertext and tag for the 64-byte wrapped plaintext |
| 32 | HMAC-SHA-256 commitment over the preceding bytes |

The wrapped plaintext is a 32-byte random data key and a 32-byte payload header. HKDF-SHA-256 derives the wrapping key from the master key, the envelope salt and info `EAF5 recovery wrapping key`. The wrapping nonce is zero under its per-file derived key. The envelope salt is additional authenticated data.

The commitment key is HKDF-SHA-256 of the data key with default salt and info `EAF5 header commitment`. The payload key is HKDF-SHA-256 of the data key with the commitment as salt and info `EAF5 payload key`. Both outputs are 32 bytes.

The protected payload header contains `EAF5FILE`, a random 16-byte payload salt and the eight-byte padded length. The plaintext begins with the eight-byte exact length of the basename metadata and file bytes combined. A two-byte basename length, basename bytes, file bytes and zero padding follow. The padded length is the smallest fitting power of two, with a 64 KiB minimum.

The writer splits the payload into chunks of at most 1 MiB. HKDF-Extract-SHA-256 takes the payload salt and payload key. HKDF-Expand-SHA-256 derives a 32-byte key per chunk with info `EAF5 AES-256-GCM` followed by its eight-byte index. The AES-GCM nonce is four zero bytes followed by that index. Additional authenticated data is the protected payload header followed by the chunk index.

The reader verifies the padding and exact ciphertext length. The application authenticates the entire file before publishing restored bytes. Tests reject older format fixtures, altered headers and chunks, spliced payloads, extra bytes and unsafe basenames.
