#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

package_dir=$(mktemp -d)
trap 'rm -rf -- "$package_dir"' EXIT
version=0.2.1
build() {
  local os=$1 arch=$2 output=$3 linker_flags=${4:--s -w}
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" GOAMD64=v1 go build \
    -trimpath -buildvcs=false -ldflags="$linker_flags" -o "$output" .
}

build linux amd64 "$package_dir/linux"
build windows amd64 "$package_dir/windows-cli.exe"
build windows amd64 "$package_dir/windows-gui.exe" "-s -w -H=windowsgui"
build darwin amd64 "$package_dir/macos-intel"
build darwin arm64 "$package_dir/macos-apple-silicon"

mkdir -p dist
python3 - "$package_dir" "$version" <<'PY'
import hashlib
import plistlib
from pathlib import Path
import sys
from zipfile import ZIP_DEFLATED, ZipFile

temp, version = Path(sys.argv[1]), sys.argv[2]
prefix = f"encryption-assistant-{version}"
dist = Path("dist")
archives = []

def new_archive(target):
    archive = dist / f"{prefix}-{target}.zip"
    archives.append(archive)
    return ZipFile(archive, "w", ZIP_DEFLATED)

with new_archive("linux-x86_64") as archive:
    archive.write(temp / "linux", "encryption-assistant")
    archive.write("README.md")

with new_archive("windows-x86_64") as archive:
    archive.write(temp / "windows-gui.exe", "Encryption Assistant.exe")
    archive.write(temp / "windows-cli.exe", "encryption-assistant.exe")
    archive.write("README.md")

plist = {
    "CFBundleExecutable": "EncryptionAssistant",
    "CFBundleIdentifier": "app.encryption-assistant.desktop",
    "CFBundleName": "Encryption Assistant",
    "CFBundleDisplayName": "文件加密助手",
    "CFBundlePackageType": "APPL",
    "CFBundleShortVersionString": version,
    "CFBundleVersion": version,
    "NSHighResolutionCapable": True,
}
for target, source in [
    ("macos-intel-x86_64", "macos-intel"),
    ("macos-apple-silicon-arm64", "macos-apple-silicon"),
]:
    with new_archive(target) as archive:
        bundle = "Encryption Assistant.app/Contents"
        archive.writestr(f"{bundle}/Info.plist", plistlib.dumps(plist))
        archive.write(temp / source, f"{bundle}/MacOS/EncryptionAssistant")
        archive.write(temp / source, "encryption-assistant")
        archive.write("README.md")

sources = [Path(name) for name in (".gitignore", "go.mod", "go.sum", "main.go", "main_test.go", "README.md")]
sources.extend(sorted(Path("internal").rglob("*.go")))
sources.append(Path("scripts/package.sh"))
with new_archive("source") as archive:
    for source in sources:
        archive.write(source, f"{prefix}/{source.as_posix()}")
with (dist / "SHA256SUMS").open("w", encoding="ascii") as checksums:
    for archive in archives:
        with archive.open("rb") as file:
            digest = hashlib.file_digest(file, "sha256").hexdigest()
        checksums.write(f"{digest}  {archive.name}\n")
PY
