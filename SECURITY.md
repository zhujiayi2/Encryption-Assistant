# Security model

New files use an authenticated envelope with a fresh random 256-bit data key for each file. AES-256-GCM protects the payload, and HKDF-SHA-256 derives file and chunk keys. New protected key files use Argon2id with 256 MiB of memory, three iterations and four lanes, followed by AES-256-GCM. Only the current passphrase-protected key file and ciphertext formats are accepted. Use a long, unique passphrase and keep the key file separate from its ciphertext.

## Trust boundary

- The local operating system, application binary, input directory and output directory must be trusted.
- A compromised endpoint can read keys and plaintext available on that endpoint.
- New ciphertext hides the original basename and exact length. The encrypted file begins with a random salt. The format identifier and payload header are authenticated and encrypted. The source extension, padded length class, ciphertext filesystem metadata and ZIP entry count remain visible. An observer can still infer that the data is encrypted. ZIP entry names use generated office labels and random numbers.
- Output paths are never overwritten. A filesystem without native no-replace publishing may expose a new output path while authenticated data is copied.
- Named stages can survive sudden termination. New marked stages are eligible for cleanup after 24 hours when the same output directory is reused. Active, unrecognized and unsupported-lock stages are excluded.
- Passwords are read in masked native dialogs or a terminal. Go and platform UI frameworks may retain copies beyond the application's best-effort clearing. The desktop app keeps an unlocked passphrase in memory only until the current task ends, so several files can be processed with one prompt.

## Verification

[Audit remediation](AUDIT-REMEDIATION.md) records acceptance coverage and outstanding work. [Format vectors](FORMAT-VECTORS.md) provide independent known-answer data. CI runs race-enabled tests, package verification, an envelope parser fuzz test and mounted FAT32/exFAT tests.

GitHub build attestations, when available, authenticate the repository and build workflow associated with archive bytes:

```sh
gh attestation verify path/to/archive.zip --repo zhujiayi2/Encryption-Assistant
```

Platform code signatures and notarization are independent controls. Release notes identify the signing and validation status of each release.
