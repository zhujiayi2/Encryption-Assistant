# Changelog

## 0.5.5

- Refresh the main window with a frosted background, clearer typography and a dedicated action panel.
- Use native desktop buttons and a consistent layout across Windows, macOS and Linux. Align the output filename label and menu.
- Rename the default output option to **Random names**.
- Reduce first-window drawing on Windows and defer secondary icon or dialog setup on Linux and macOS.

## 0.5.3

- Windows redraws the app at the current monitor's DPI and loads appropriately sized icons. The desktop layout adapts when resized or maximised.
- Open the window before checking the last-used key, and defer Windows file picker initialisation until needed.
- File sizes use KB, MB, GB and larger units as appropriate. Select multiple rows to encrypt, decrypt or remove them in one operation.
- Choose random office filenames or keep original filenames for encrypted copies, including entries in an encrypted-files ZIP.

## 0.5.2

- New key files default to `private.key`.
- The selected files table shows names, exact sizes, modification times and locations. Columns resize to fit their content, with scrollbars when needed.
- Remove individual entries from the selection. After adding items, the file picker button reads **Add more files…**
- Align the title icon, improve status message typography and spacing, and give action buttons clearer labels, rounded corners and hover feedback.

## 0.5.1

- Reworked the desktop layout with a scrollable list of every selected item and a visible drag-and-drop prompt.
- Lowered the minimum passphrase length for new keys to 12 characters.

## 0.5.0

- Click Encrypt with multiple items selected to choose between an outer ZIP and separate encrypted copies.
- Use Singapore English throughout the desktop application.
- Encrypt the file format identifier and payload header. Require the current ciphertext and protected key formats, with a 16-character minimum for new key passphrases.

## 0.4.0

- This release uses a new ciphertext format. Open earlier encrypted files with the release that created them. Existing keys can encrypt and decrypt files in the new format.

- Encrypted copies keep their original extensions and add `-en` to the filename. Decrypt removes this marker from the suggested output name.
- Adding multiple files on the second selection offers to save the encrypted copies in one ZIP archive.
- The desktop interface follows the system language, with English and Simplified Chinese translations.

## 0.3.3

- Saving now keeps the file extension. If you retyped the name in the save window, Windows could drop the extension (for example saving `test` instead of `test.docx`), so the file would not open. The save window now shows the file type, and the app adds the extension if it is missing, on every platform.
- New app icon: a white padlock on a blue tile. It replaces the Windows security shield and the generic Linux icon, and is used for the program, the window, the taskbar or Dock, and the Linux menu entry.
- Windows and macOS packages now contain only **Encryption Assistant** at the top level. The command-line tool has moved into a `command-line` folder, so the two are no longer confused.

## 0.3.2

- Fixed Windows: the passphrase window opened once, then failed every later time with "Could not open the passphrase window: The parameter is incorrect." This meant Encrypt and Decrypt failed after you created a key, and after a first unlock. Closing the window made Windows delete a colour brush the app still needed. The window is now set up once and keeps its own brush.
- New tests open the real passphrase windows on Windows (x86-64 and ARM64) and macOS (Intel and Apple Silicon) on every build. They cancel, unlock, retry and create a key, several times in a row.

## 0.3.1

- Fixed Windows: unlocking or creating a key could fail with "Could not open the passphrase window: The parameter is incorrect." The redesigned Windows window passed memory to Windows in a way that let Go move it during the call. Every Windows call now passes memory the safe way, and a test checks this on every build. The same fault could also have disturbed file dialogs and the message loop.
- The release workflow now creates the version tag itself when it does not exist yet, and stops with a clear message if a release with that version already exists, instead of leaving the new packages in an unpublished draft.

## 0.3.0

- Redesigned desktop app: three clearly numbered steps (key, files, encrypt or decrypt), a status banner that tells you what to do next, a progress bar, and buttons that are only enabled when they can be used.
- New key passphrases need at least 8 characters with an uppercase letter, a lowercase letter and a special character. The rules are shown while you type, with a tick for each one met, and **Create key** is enabled only once all are met and both entries match. This replaces the unexplained 16-character minimum that made key creation fail.
- A wrong passphrase is asked for again (up to three times) instead of failing the whole operation. A "Show passphrase" option was added on Windows and Linux.
- Encrypting or decrypting several items asks for the passphrase once and for a single destination folder, instead of once per file.
- Files can be added with **Add files…** (multiple selection) and **Add folder…**, as well as by drag and drop.
- The app remembers the last key used, and explains errors in plain language.
- All text in the app, packaging and documentation is now in English.
- Removed recipient sharing (`share-keygen`, `share-encrypt`, `share-decrypt`) and its dependencies, filippo.io/age and filippo.io/hpke. The `required_sharing_recipient` policy field is still accepted but ignored.
- Windows: modern visual styles, Segoe UI fonts and sharp text on high-DPI screens.

Keys protected under earlier versions keep working with their existing passphrases.

## 0.2.2

- Added multi-recipient sharing, a YubiKey plug-in entry point, desktop drag and drop, administrator policy and signed update staging.
- Added Argon2id passphrase-protected key files and the `keyprotect` command, keeping the EAF v2 format.
- Desktop file operations show progress and can be cancelled.
- Added `encrypt-dir`, which streams a folder into a TAR archive and encrypts it, plus batch encryption and decryption commands.
- Added a preview envelope format with a data key per file and optional length padding.
- Decryption verifies the whole file first, then authenticates and decrypts again. Added the `verify` command to check integrity only.
- Uses each platform's native no-replace publishing where available, and exclusive creation with copying elsewhere.
- Fixed how pointers are passed to Win32 for file dialogs, window creation and the message loop.
- The project is licensed under Apache-2.0. Releases include third-party licences, a build manifest and file checksums.
- Added Linux and Windows ARM64 ZIPs, Linux Debian packages, a LoongArch64 command-line package, cross-platform CI and parser fuzzing.

## 0.2.1

- Released the EAF v2 native desktop app and command line. Experimental EAF v1 files are not supported.
