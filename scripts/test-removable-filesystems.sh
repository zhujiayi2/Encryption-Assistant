#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

scratch=$(mktemp -d)
mountpoint="$scratch/mnt"
mkdir "$mountpoint"
cleanup() {
  if mountpoint -q "$mountpoint"; then sudo umount "$mountpoint"; fi
  rm -rf -- "$scratch"
}
trap cleanup EXIT
go build -o "$scratch/encryption-assistant" .
tool="$scratch/encryption-assistant"
printf 'removable filesystem validation\n' > "$scratch/plain.txt"
"$tool" keygen -out "$scratch/test.key"

for filesystem in vfat exfat; do
  image="$scratch/$filesystem.img"
  truncate -s 80M "$image"
  if [[ $filesystem == vfat ]]; then
    mkfs.fat -F 32 "$image"
  else
    mkfs.exfat "$image"
  fi
  sudo mount -t "$filesystem" -o "loop,uid=$(id -u),gid=$(id -g),umask=077" "$image" "$mountpoint"

  "$tool" encrypt -key "$scratch/test.key" -in "$scratch/plain.txt" -out "$mountpoint/result.eaf"
  "$tool" verify -key "$scratch/test.key" -in "$mountpoint/result.eaf"
  "$tool" decrypt -key "$scratch/test.key" -in "$mountpoint/result.eaf" -out "$mountpoint/restored.txt"
  cmp "$scratch/plain.txt" "$mountpoint/restored.txt"
  if "$tool" keygen -out "$mountpoint/restored.txt"; then
    echo "Unexpected overwrite on $filesystem" >&2
    exit 1
  fi
  cmp "$scratch/plain.txt" "$mountpoint/restored.txt"
  test -z "$(find "$mountpoint" -maxdepth 1 -name '.eaf-stage-*' -print -quit)"
  sudo umount "$mountpoint"
done
