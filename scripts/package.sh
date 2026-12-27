#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p dist
package_dir=$(mktemp -d dist/.build-XXXXXX)
trap 'rm -rf -- "$package_dir"' EXIT
version=$(cat VERSION)
build() {
  local os=$1 arch=$2 output=$3 extra_flags=${4:-}
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" GOAMD64=v1 go build \
    -trimpath -buildvcs=false -ldflags="-s -w -X main.version=$version $extra_flags" -o "$output" .
}

for arch in amd64 arm64; do
  build linux "$arch" "$package_dir/linux-$arch"
  build windows "$arch" "$package_dir/windows-cli-$arch.exe"
  build windows "$arch" "$package_dir/windows-gui-$arch.exe" "-H=windowsgui"
  build darwin "$arch" "$package_dir/macos-$arch"
done
build linux loong64 "$package_dir/linux-loong64"

go list -m -json github.com/ebitengine/purego golang.org/x/sys golang.org/x/crypto golang.org/x/term > "$package_dir/modules.json"
go version > "$package_dir/go-version"
python3 - "$package_dir" "$version" <<'PY'
import hashlib
import json
import plistlib
import os
import shutil
import subprocess
from pathlib import Path
import sys
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

temp, version = Path(sys.argv[1]), sys.argv[2]
prefix = f"encryption-assistant-{version}"
dist = temp / "deliverables"
dist.mkdir()
artifacts = []
redistribution = [Path(name) for name in ("README.md", "SECURITY.md", "MANAGEMENT.md", "LICENSE", "NOTICE")]
redistribution.extend(sorted(Path("licenses").glob("*")))

decoder = json.JSONDecoder()
modules = (temp / "modules.json").read_text()
components = []
while modules.strip():
    module, end = decoder.raw_decode(modules.lstrip())
    modules = modules.lstrip()[end:]
    name, ver = module["Path"], module["Version"]
    components.append({
        "type": "library", "name": name, "version": ver,
        "purl": f"pkg:golang/{name}@{ver}",
    })
components.append({
    "type": "framework", "name": "Go",
    "version": (temp / "go-version").read_text().split()[2].removeprefix("go"),
})
sbom_name = f"{prefix}-sbom.cdx.json"
sbom = (json.dumps({
    "$schema": "http://cyclonedx.org/schema/bom-1.6.schema.json",
    "bomFormat": "CycloneDX", "specVersion": "1.6", "version": 1,
    "metadata": {"component": {
        "type": "application", "name": "Encryption Assistant", "version": version,
    }},
    "components": components,
}, indent=2) + "\n").encode()
(dist / sbom_name).write_bytes(sbom)

def new_archive(target):
    archive = dist / f"{prefix}-{target}.zip"
    artifacts.append(archive)
    return ZipFile(archive, "w")

def put(archive, name, data, executable=False):
    entry = ZipInfo(name)
    entry.create_system = 3
    mode = 0o755 if executable else 0o644
    entry.external_attr = (0o100000 | mode) << 16
    archive.writestr(entry, data, compress_type=ZIP_DEFLATED, compresslevel=9)

def add(archive, path, name=None, executable=False):
    path = Path(path)
    put(archive, name or path.as_posix(), path.read_bytes(), executable)

def add_notices(archive):
    for path in redistribution:
        add(archive, path)
    put(archive, sbom_name, sbom)

for arch, label in (("amd64", "x86_64"), ("arm64", "arm64")):
    with new_archive(f"linux-{label}") as archive:
        add(archive, temp / f"linux-{arch}", "encryption-assistant", executable=True)
        add_notices(archive)
        add(archive, "packaging/encryption-assistant.desktop", "encryption-assistant.desktop")
        add(archive, "packaging/icons/encryption-assistant-256.png", "encryption-assistant.png")

    if shutil.which("dpkg-deb"):
        tree = temp / f"deb-{arch}"
        paths = {
            "DEBIAN": tree / "DEBIAN",
            "bin": tree / "usr/bin",
            "applications": tree / "usr/share/applications",
            "doc": tree / "usr/share/doc/encryption-assistant",
        }
        for directory in paths.values():
            directory.mkdir(parents=True)
        (paths["DEBIAN"] / "control").write_text(
            f"Package: encryption-assistant\nVersion: {version}\nArchitecture: {arch}\n"
            "Maintainer: Encryption Assistant contributors\nSection: utils\n"
            "Priority: optional\nDepends: libgtk-3-0 | libgtk-3-0t64\n"
            "Description: Offline native file encryption and verification\n",
            encoding="utf-8",
        )
        shutil.copyfile(temp / f"linux-{arch}", paths["bin"] / "encryption-assistant")
        (paths["bin"] / "encryption-assistant").chmod(0o755)
        shutil.copyfile("packaging/encryption-assistant.desktop", paths["applications"] / "encryption-assistant.desktop")
        for px in (16, 24, 32, 48, 64, 128, 256, 512):
            icon_dir = tree / f"usr/share/icons/hicolor/{px}x{px}/apps"
            icon_dir.mkdir(parents=True)
            shutil.copyfile(f"packaging/icons/encryption-assistant-{px}.png", icon_dir / "encryption-assistant.png")
        for path in redistribution:
            destination = paths["doc"] / path
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(path, destination)
        copyright_text = (Path("NOTICE").read_text() + "\n" + Path("LICENSE").read_text())
        (paths["doc"] / "copyright").write_text(copyright_text)
        (paths["doc"] / sbom_name).write_bytes(sbom)
        for path in [tree, *tree.rglob("*")]:
            path.chmod(0o755 if path.is_dir() or path == paths["bin"] / "encryption-assistant" else 0o644)
        deb = dist / f"{prefix}-linux-{label}.deb"
        subprocess.run(
            ["dpkg-deb", "--root-owner-group", "--build", str(tree), str(deb)],
            env={**os.environ, "SOURCE_DATE_EPOCH": "0"},
            check=True,
        )
        artifacts.append(deb)

    with new_archive(f"windows-{label}") as archive:
        add(archive, temp / f"windows-gui-{arch}.exe", "Encryption Assistant.exe", executable=True)
        add(archive, temp / f"windows-cli-{arch}.exe", "command-line/encryption-assistant.exe", executable=True)
        add_notices(archive)

with new_archive("linux-loongarch64-cli") as archive:
    add(archive, temp / "linux-loong64", "encryption-assistant", executable=True)
    add_notices(archive)

plist = {
    "CFBundleExecutable": "EncryptionAssistant",
    "CFBundleIconFile": "AppIcon",
    "CFBundleIdentifier": "app.encryption-assistant.desktop",
    "CFBundleDevelopmentRegion": "en",
    "CFBundleLocalizations": ["en", "zh-Hans"],
    "CFBundleName": "Encryption Assistant",
    "CFBundleDisplayName": "Encryption Assistant",
    "CFBundlePackageType": "APPL",
    "CFBundleShortVersionString": version,
    "CFBundleVersion": version,
    "NSHighResolutionCapable": True,
}
for target, arch in (
    ("macos-intel-x86_64", "amd64"), ("macos-apple-silicon-arm64", "arm64"),
):
    with new_archive(target) as archive:
        bundle = "Encryption Assistant.app/Contents"
        put(archive, f"{bundle}/Info.plist", plistlib.dumps(plist))
        add(archive, "packaging/icons/AppIcon.icns", f"{bundle}/Resources/AppIcon.icns")
        binary = temp / f"macos-{arch}"
        add(archive, binary, f"{bundle}/MacOS/EncryptionAssistant", executable=True)
        add(archive, binary, "command-line/encryption-assistant", executable=True)
        add_notices(archive)

sources = redistribution + [Path(name) for name in (
    ".gitignore", "go.mod", "go.sum", "main.go", "main_test.go", "update.go",
    "VERSION", "CHANGELOG.md", "FORMAT-VECTORS.md", "AUDIT-REMEDIATION.md", "packaging/encryption-assistant.desktop", ".github/workflows/ci.yml",
    "scripts/make-icons.py", "internal/client/icon.png", "rsrc_windows_amd64.syso", "rsrc_windows_arm64.syso", "main_windows_test.go", ".github/workflows/release.yml", "scripts/package.sh", "scripts/test-removable-filesystems.sh",
)]
sources.extend(sorted(Path("internal").rglob("*.go")))
sources.extend(sorted(Path("packaging/icons").glob("*")))
sources.extend(sorted(Path("cmd").rglob("*.go")))
with new_archive("source") as archive:
    for source in sorted(sources):
        add(archive, source, f"{prefix}/{source.as_posix()}", executable=source.suffix == ".sh")
with (dist / "SHA256SUMS").open("w", encoding="ascii") as checksums:
    for artifact in sorted([*artifacts, dist / sbom_name]):
        with artifact.open("rb") as file:
            digest = hashlib.file_digest(file, "sha256").hexdigest()
        checksums.write(f"{digest}  {artifact.name}\n")
for artifact in [*artifacts, dist / sbom_name, dist / "SHA256SUMS"]:
    artifact.replace(Path("dist") / artifact.name)
PY
