# Administrator policy and trusted updates

## Administrator policy

Policy file locations:

| Platform | Policy file |
|---|---|
| Linux | `/etc/encryption-assistant/policy.json` |
| macOS | `/Library/Application Support/Encryption Assistant/policy.json` |
| Windows | `%ProgramData%\Encryption Assistant\policy.json` |

On Linux and macOS the folder and file must be owned by root, with no write access for the group or other users. On Windows they must be owned by SYSTEM or Administrators, and only those two may have write access. Without a policy file, nothing is enforced.

```json
{
  "require_protected_keys": true,
  "require_padded_envelope": true,
  "disable_updates": false
}
```

- `require_protected_keys` requires EAF key files to be passphrase-protected. Older raw keys can still be wrapped with `keyprotect`.
- `require_padded_envelope` makes new encrypted files use the padded EAF envelope.
- `disable_updates` turns off the `update` command.

`required_sharing_recipient` from v0.2.x policy files is still accepted so existing deployments keep working, but it has no effect: recipient sharing was removed in v0.3.0.

These controls apply to this app only. Application execution policies on the operating system must be managed separately.

## Publishing a release

1. Set `VERSION` and add a `CHANGELOG.md` entry, then merge into `main`.
2. Make sure the repository secret `UPDATE_SIGNING_SEED` is set (see below).
3. On GitHub, open **Actions → Publish versioned release → Run workflow**, choose `main`, enter the version tag (for example `v0.3.1`) and click **Run workflow**.

The workflow creates the tag from `main` if it does not exist, checks that it matches `VERSION`, runs the tests, builds and signs every package and publishes the release. Do not create the release or tag by hand first: if a release with that version already exists, the workflow stops and asks you to delete it.

## Update signing

```sh
go run ./cmd/update-sign -key /secure/update.seed -public update.pub
go run ./cmd/update-sign -key /secure/update.seed -dist dist
```

Distribute `update.pub` through a trusted channel and commit it to the repository as `release/update.pub`. The GitHub release workflow reads the hex-encoded seed from the repository secret `UPDATE_SIGNING_SEED`. Never ship the private key with a release.

```sh
encryption-assistant update -trust-key update.pub
encryption-assistant update -trust-key update.pub -stage-dir updates -interval 6h
encryption-assistant update -trust-key update.pub -install-dir apps -interval 6h
```

A trusted manifest must pass Ed25519 verification, must not have expired, and must name a newer version than the one running. Downloads are checked against the signed platform, file name, length and SHA-256. The second command checks periodically and stages new ZIP files automatically. The third command installs the verified app into a new version folder. The command exits once staging or installation finishes; the running version is kept, and the new one is not started automatically.
