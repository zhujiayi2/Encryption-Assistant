# Security model

Encryption Assistant provides locally authenticated file encryption. EAF v2 uses AES-256-GCM with per-file random salt and HKDF-SHA-256. A random 256-bit key is required. The protected key-file format uses Argon2id with 64 MiB memory and three iterations, followed by AES-256-GCM. New passphrases need at least 8 characters, including an uppercase letter, a lowercase letter and a special character; this is a minimum, and longer passphrases are stronger. The EAF v3 envelope and length padding are explicitly marked previews.

## Trust boundary

- The local operating system, application binary, input directory and output directory must be trusted.
- A compromised endpoint can read keys and plaintext available on that endpoint.
- EAF v2 exposes plaintext length. Padded envelopes expose the padded length. File names are managed by the caller.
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
