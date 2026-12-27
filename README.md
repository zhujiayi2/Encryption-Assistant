# Encryption Assistant

[Download the latest release](https://github.com/zhujiayi2/Encryption-Assistant/releases/latest)

> [!IMPORTANT]
> **For use in Singapore only.** Do not use this software for any unlawful purpose. To the extent permitted by applicable law, the author accepts no liability for file corruption, data loss or improper use.

Encryption Assistant encrypts, verifies and restores files locally. The desktop application uses Singapore English (en-SG).

> [!WARNING]
> **Breaking change in v0.5.0.** This version requires newly created key files and accepts only the v0.5.0 ciphertext format. Use the version that created an older file to recover it before encrypting it again. Keep the older key until you have checked the recovered files.

| Platform | Architecture | Release format |
|---|---|---|
| Windows | x86-64, ARM64 | ZIP, desktop app and command line |
| macOS 13+ | Intel, Apple Silicon | ZIP, app bundle and command line |
| Linux | x86-64, ARM64 | ZIP and DEB, GTK 3 desktop app and command line |
| Linux | LoongArch64 | ZIP, command line only |

[Releases](https://github.com/zhujiayi2/Encryption-Assistant/releases) · [Changelog](CHANGELOG.md) · [Security model](SECURITY.md) · [Administrator policy](MANAGEMENT.md) · [Audit remediation](AUDIT-REMEDIATION.md) · [Test vectors](FORMAT-VECTORS.md)

## Using the desktop app

Open Encryption Assistant.

1. **Your key.** Click **Choose key…** to use an existing key, or **Create new key…** to create one. The suggested name is `private.key`. The app remembers the key you used last.
2. **Your files.** Click **Add files…** or **Add folder…**, or drag files and folders into the window. The table shows each item's name, size, modification time and location. Use Ctrl-click (Command-click on macOS) to select individual rows, or Shift-click to select a range. Click **Remove selected** to take those rows out of the list. With no rows selected, **Encrypt** and **Decrypt** process the entire list.
3. **Output filenames.** Choose **Random office names** to save encrypted copies with names such as `Memo-4827160359.pdf`, or **Keep original names** to leave their names visible. Both choices keep file extensions. With **Keep original names**, an encrypted folder uses its name followed by `.enc`.
4. **Encrypt or decrypt.** When encrypting multiple items, choose whether to save the encrypted copies in a single ZIP. **Output filenames** applies to the ZIP entries. Extract the entries before decrypting them. Choose a destination folder for decryption. The original name is restored after verification. A folder decrypts to a TAR archive with its original folder name. Existing files are never overwritten.

When you process several items at once, the app asks once for a folder to save the results in, and asks for your passphrase only once.

### Passphrase rules

New keys are protected with a passphrase. It must have:

- at least 12 characters
- an uppercase letter (A-Z)
- a lowercase letter (a-z)
- a special character, e.g. `! @ # $ % & *` (digits and spaces do not count)

The app shows these rules while you type and ticks each one off. **Create key** stays disabled until all of them are met and both entries match. If you type the wrong passphrase when unlocking a key, you are asked again, up to three times.

Keep a backup of your key file somewhere safe, such as a USB drive. Without the key and its passphrase, encrypted files cannot be recovered.

## Command line

To use the app, open **Encryption Assistant**. The command-line tool is for scripts and advanced use. On Windows and macOS it is in the `command-line` folder of the ZIP. On Linux the same `encryption-assistant` program does both: run it with no arguments, or with `ui`, to open the app.

```sh
encryption-assistant keygen -out archive.key
encryption-assistant encrypt -key archive.key -in report.pdf -out-dir sealed
# Use the generated filename from sealed in the next two commands.
encryption-assistant verify -key archive.key -in sealed/Memo-4827160359.pdf
encryption-assistant decrypt -key archive.key -in sealed/Memo-4827160359.pdf -out-dir restored
```

Create the destination directories before running these commands. An explicit `-out` filename overrides automatic naming.

| Command | Purpose |
|---|---|
| `ui` | Open the desktop app |
| `keygen` | Create a random 256-bit key protected by a passphrase |
| `encrypt` | Encrypt a file |
| `encrypt-dir` | Stream a folder into a TAR archive and encrypt it |
| `encrypt-batch` / `decrypt-batch` | Process several files into a folder, keeping results that finished before any failure |
| `verify` | Check a whole encrypted file without writing the plaintext |
| `decrypt` | Fully authenticate, then decrypt into a new file |

## Security design

- **File encryption** · AES-256-GCM, HKDF-SHA-256, 1 MiB chunks. The header and chunk numbers are authenticated.
- **Key files** · Every key file is protected with Argon2id and AES-256-GCM. Unlock it in the desktop passphrase dialogue or an interactive terminal.
- **Saving output** · Results are published only after verification, and never replace existing files. Where the platform cannot publish atomically, the app creates the file exclusively and copies into it. Linux prefers anonymous staging.
- **Metadata privacy** · The original name, exact length and format markers are encrypted. The retained extension and the padded ciphertext size are visible. An outer ZIP also reveals its entry count. Padding starts at 64 KiB and increases in powers of two.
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
