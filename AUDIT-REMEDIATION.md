# Audit remediation record

Tracked against the *Security & Architecture Audit* dated 2026-12-09, first addressed in v0.2.1 and updated for v0.3.0. The native offline client keeps EAF v2. The owner confirmed that experimental v0.1 files stay unsupported, that the project uses Apache-2.0, and that markets requiring Chinese national (SM) cryptography certification are out of scope for now.

| Item | Status | Current result or remaining work |
|---|---|---|
| C1 Key management | Partly done | Added Argon2id/AES-GCM passphrase-protected key files. The desktop app and terminal can create and unlock them, and the terminal can wrap older keys. v0.3.0 shows the passphrase rules (8+ characters, upper and lower case, a special character) while typing and asks again after a wrong passphrase. An EAF v3 symmetric recovery-slot preview exists. Recipient sharing (age and the YubiKey plug-in) was removed in v0.3.0 at the owner's request. Operating-system keychain integration is still to do. |
| C2 Legacy format | Decided | EAF v2 is kept. EAF v1 is rejected, as decided by the owner, with a regression test. |
| H1 Publishing output | Implemented, awaiting target-machine testing | Linux anonymous staging or no-replace rename, macOS exclusive rename, Windows no-replace MoveFileEx. Where native publishing is unsupported, exclusive creation then copying. Linux native named staging, concurrency and copying have been tested. The FAT32/exFAT mount tests pass on GitHub Actions. Network shares are still to be verified. |
| H2 Plaintext staging | Partly done | The file is fully authenticated, then authenticated chunk by chunk again, and the digests of both passes are compared. Linux prefers anonymous staging; elsewhere a hidden staging folder is used. Named staging files can survive a forced exit; they are reclaimed using markers, a timeout and non-blocking file locks. |
| H3 Trusted distribution | Partly done | Reproducible builds, SBOM, checksum list and amd64/ARM64 Debian packages. The release workflow configures GitHub build provenance. Windows signing and MSI/MSIX, macOS signing, notarisation and installer, a signed checksum list, RPM and Kylin store packages are still to do. Apple signing and notarisation were confirmed as not required for current releases. Publicly trusted Windows signing is not yet configured. The formal update channel requires the repository signing secret and matching public key; the release workflow stops if either is missing. |
| H4 Platform architectures | Builds added, awaiting device testing | Added ARM64 for Linux and Windows, and a LoongArch64 command-line package for Linux. A native LoongArch desktop app and Kylin UKUI testing are still to do. |
| H5 SM cryptography | Confirmed out of scope | The AES suite stays. |
| H6 Windows FFI | Fixed, awaiting device testing | Win32 calls convert Go pointers to uintptr directly in argument position. The Windows runner tests and window start-up check pass; GUI stress tests are still to run. The v0.3.0 window was rebuilt with Common Controls 6 and DPI awareness and needs hands-on checking on Windows 10 and 11. |
| M1 Metadata | Partly done | EAF v2 keeps its format; the envelope preview can use PADME padding to hide the exact length. Private file names and random naming are still to do. |
| M2 Key commitment | To do | The v3 preview has a header key commitment and recovery-slot types; v2 still reports damage and a wrong key with the same authentication error. |
| M3 Format extensibility | To do | The v3 preview carries version, suite and recovery-slot type, but the format is not final. |
| M4 Progress and cancelling | Implemented, awaiting cross-platform testing | The desktop app shows progress; cancelling stops the task before anything is published and cleans up staging. A system call already in progress must return first. |
| M5 Overwrite handling | Partly done | Both the desktop app and command line refuse to overwrite, and the operating system enforces this again when saving. v0.3.0 checks batch destinations before starting and explains clashes in plain language. |
| M6 Folders and batches | Done | The command line streams folders into TAR and encrypts them without staging plaintext, and offers batch commands. The v0.3.0 desktop app accepts several files and folders (by dialog or drag and drop), asks once for a destination folder and once for the passphrase. |
| M7 Testing | Partly done | CI, independent known-answer vectors, fuzzing, output race and copy regression tests, and v0.3.0 tests for the desktop workflow and passphrase handling. Windows/macOS tests and FAT32/exFAT mounts pass. Full GUI and Galaxy Kylin device testing are still to do. |
| M8 Linux desktop | Partly done | GTK 3 is kept, with a desktop entry and command-line packages. UKUI and Wayland testing, and MIME "open with" associations, are still to do. |
| M9 Licensing | Done | The Apache-2.0 licence, NOTICE, applicable third-party and Go licences and patent notices ship with every package. |
| L1 Keys in memory | Partly done | Best-effort clearing of entered passphrases, copies, per-chunk keys and data buffers in Go. An unlocked passphrase is kept only until the current desktop task ends. Operating-system memory locking, dump controls and runtime copies need specialist review. |
| L2 Folder durability | Implemented, awaiting target-machine testing | Unix syncs the parent folder after publishing; Windows native moves request write-through. Filesystems that refuse folder sync cannot give the same power-loss guarantee. |
| L3 Versioning | Done | VERSION is the single source of the build version, injected into the command line by the linker; the scripts generate archive versions and macOS metadata. A CHANGELOG is kept. |
| L4 Native look and feel | Partly done | v0.3.0 redesigned all three desktop windows, added Windows visual styles and DPI scaling, and a macOS app menu with Cmd+Q. A Windows version resource and app icons for each platform are still to do. |
| L5 Localisation | Done for English | All interface text, packaging and documentation are in English as of v0.3.0. Other languages would need a translation layer. |

A `verify` command was also added, which fully authenticates without writing plaintext. Formal signed distribution, device acceptance testing and an external cryptographic review need release credentials, target devices and independent reviewers respectively.

The known-vulnerability scan used Go vulnerability database snapshot `99ef9852f309c66f2a4f7262b4bb4dd6659e62be`. With Go 1.27.5 and the current dependencies, no known vulnerabilities were reported for the seven targets. A scan is not a full cryptographic review, nor proof that no vulnerabilities exist.

## Extended feature acceptance

- The desktop app accepts files and folders by dialog or drag and drop. Batches are committed one item at a time, and outputs that finished before a failure are kept.
- Administrator policy supports requiring passphrase protection and padding, and disabling updates.
- The update client verifies the Ed25519 signature, expiry, version, platform and digest, and supports periodic checks and automatic staging. The formal update channel needs its signing seed configured separately.
