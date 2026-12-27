#!/usr/bin/env bash
set -euo pipefail
export HOME
HOME=$(mktemp -d)
cleanup(){
 ./dock stop quota || true
 for d in "$HOME"/.local/share/dock*/w/quota/disk-*/; do
   if mountpoint -q "$d"; then sudo -n umount "$d" || return; fi
 done
 rm -rf -- "$HOME"
}
trap cleanup EXIT
./dock create quota --cpus 2 --memory 512m --pids 256 --disk 64m
if ./dock -w quota limits --memory 2g; then exit 1; fi
./dock -w quota run touch marker
if ./dock -w quota run dd if=/dev/zero of=big bs=1M count=90; then exit 1; fi
./dock -w quota run rm big
./dock stop quota
./dock -w quota snapshot saved
./dock -w quota limits --disk 128m --memory 1g
./dock -w quota restore saved
./dock up quota
./dock -w quota run test -f marker
./dock -w quota run dd if=/dev/zero of=big bs=1M count=75
echo 'Quota smoke passed'
