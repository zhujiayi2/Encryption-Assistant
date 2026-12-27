# Encryption Assistant

Offline file encryption, decryption and integrity checking. The desktop app and the command line both use the EAF v3 file format. Desktop operations show progress and can be cancelled. Use v0.3.3 to open ciphertext created by earlier releases. Existing keys also work with v0.4.0.

| Platform | Architecture | Release format |
|---|---|---|
| Windows | x86-64, ARM64 | ZIP, desktop app and command line |
| macOS 13+ | Intel, Apple Silicon | ZIP, app bundle and command line |
| Linux | x86-64, ARM64 | ZIP and DEB, GTK 3 desktop app and command line |
| Linux | LoongArch64 | ZIP, command line only |

[Releases](https://github.com/zhujiayi2/Encryption-Assistant/releases) · [Changelog](CHANGELOG.md) · [Security model](SECURITY.md) · [Administrator policy](MANAGEMENT.md) · [Audit remediation](AUDIT-REMEDIATION.md) · [Test vectors](FORMAT-VECTORS.md)

## Using the desktop app

Open Encryption Assistant and follow the three numbered steps:

The desktop app follows your system display language. It supports English and Simplified Chinese, and uses English for other languages.

1. **Your key.** Click **Choose key…** to use an existing key, or **Create new key…** the first time. The app remembers the key you used last.
2. **Your files.** Click **Add files…** or **Add folder…**, or drag files and folders into the window.
3. **Encrypt or decrypt.** **Encrypt** adds `-en` before the original extension, for example `report-en.pdf`. If you add multiple new files on your second file selection, you can save all the encrypted copies in one ZIP. Extract the encrypted copies from the ZIP before decrypting them. Use **Decrypt** in Encryption Assistant to open it. Decryption removes `-en` from the suggested output name. For other names it appends `.decrypted`. Original files are never changed, and existing files are never overwritten.

When you process several items at once, the app asks once for a folder to save the results in, and asks for your passphrase only once.

### Passphrase rules

New keys are protected with a passphrase. It must have:

- at least 8 characters
- an uppercase letter (A-Z)
- a lowercase letter (a-z)
- a special character, e.g. `! @ # $ % & *` (digits and spaces do not count)

The app shows these rules while you type and ticks each one off. **Create key** stays disabled until all of them are met and both entries match. If you type the wrong passphrase when unlocking a key, you are asked again, up to three times.

Keep a backup of your key file somewhere safe, such as a USB drive. Without the key and its passphrase, encrypted files cannot be recovered. Keys created by earlier versions keep working with their existing passphrases.

## Command line

To use the app, open **Encryption Assistant**. The command-line tool is for scripts and advanced use. On Windows and macOS it is in the `command-line` folder of the ZIP. On Linux the same `encryption-assistant` program does both: run it with no arguments, or with `ui`, to open the app.

```sh
encryption-assistant keygen -protect -out archive.key
encryption-assistant encrypt -key archive.key -in report.zip -out report-en.zip
encryption-assistant verify -key archive.key -in report-en.zip
encryption-assistant decrypt -key archive.key -in report-en.zip -out report-restored.zip
```

| Command | Purpose |
|---|---|
| `ui` | Open the desktop app |
| `keygen` | Create a random 256-bit key. Add `-protect` to protect it with a passphrase |
| `keyprotect` | Copy an existing key into a new passphrase-protected key file |
| `encrypt` | Encrypt a file |
| `encrypt-envelope` | Preview of an envelope with a separate data key per file. `-pad` hides the exact length |
| `encrypt-dir` | Stream a folder into a TAR archive and encrypt it |
| `encrypt-batch` / `decrypt-batch` | Process several files into a folder, keeping results that finished before any failure |
| `verify` | Check a whole encrypted file without writing the plaintext |
| `decrypt` | Fully authenticate, then decrypt into a new file |

## Security design

- **File encryption** · AES-256-GCM, HKDF-SHA-256, 1 MiB chunks. The header and chunk numbers are authenticated.
- **Key files** · Random raw keys, or keys wrapped with an Argon2id-derived passphrase key. Protected keys are unlocked in a desktop passphrase window or an interactive terminal. The desktop app always creates protected keys.
- **Saving output** · Results are published only after verification, and never replace existing files. Where the platform cannot publish atomically, the app creates the file exclusively and copies into it. Linux prefers anonymous staging.
- **Container overhead** · A 32-byte header and a 16-byte authentication tag per chunk. The EAF v3 header records the original length; the padded envelope preview reveals only a length range.
- **Threat model** · Protects encrypted files at rest from anyone without the key. Keys, decrypted data and the computer itself must be protected separately. A forced shutdown can leave a named staging file behind.

## Updates

The `update` command checks the Ed25519 signature, version, platform and file digest. It can check on a schedule, stage a ZIP, or install a new version alongside the old one. The update channel uses a separately distributed trusted public key. See [Administrator policy](MANAGEMENT.md).

## Building

```sh
go test ./...
go build -o encryption-assistant .
bash scripts/package.sh
```

Building needs Go 1.27.5, Python 3.11 and Bash. The Debian packages need `dpkg-deb`. Releases include a SHA-256 checksum list, a CycloneDX SBOM and licence notices. The Linux desktop app needs GTK 3.

## Licence

[Apache-2.0](LICENSE) · [Third-party notices](NOTICE)
