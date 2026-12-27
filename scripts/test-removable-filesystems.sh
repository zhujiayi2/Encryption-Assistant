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
for filesystem in vfat exfat; do
  image="$scratch/$filesystem.img"
  truncate -s 80M "$image"
  if [[ $filesystem == vfat ]]; then
    mkfs.fat -F 32 "$image"
  else
    mkfs.exfat "$image"
  fi
  sudo mount -t "$filesystem" -o "loop,uid=$(id -u),gid=$(id -g),umask=077" "$image" "$mountpoint"

  EA_MOUNTED_TEST_DIR="$mountpoint" go test -count=1 -run '^TestCLIOutputCommit$' .
  sudo umount "$mountpoint"
done
