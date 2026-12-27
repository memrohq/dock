#!/usr/bin/env bash
set -euo pipefail
export HOME DOCK_CONFIRM_DISK=1
HOME=$(mktemp -d)
cleanup(){
 for name in quota-child quota; do
   if compgen -G "$HOME/.local/share/dock*/w/$name" >/dev/null; then
     ./dock stop "$name" || return
     ./dock -w "$name" limits --disk none || return
   fi
 done
 if grep -Fq "$HOME/" /etc/fstab; then return 1; fi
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
./dock -w quota run truncate -s 1 big
./dock stop quota
dir=("$HOME"/.local/share/dock*/w/quota/disk-*/)
umount "${dir[0]}"
mkdir "$HOME/bin"
printf '#!/bin/sh\nexit 1\n' >"$HOME/bin/sudo"
chmod +x "$HOME/bin/sudo"
PATH="$HOME/bin:$PATH" ./dock up quota
./dock -w quota run test -f marker
./dock stop quota
./dock fork quota quota-child --snapshot saved
./dock -w quota-child run test -f marker
./dock stop quota-child
./dock -w quota-child limits --disk none
./dock -w quota limits --disk none
if grep -F "$HOME/" /etc/fstab; then exit 1; fi
./dock up quota
./dock -w quota run test -f big
echo 'Quota smoke passed'
