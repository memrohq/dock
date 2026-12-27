#!/bin/bash
set -euo pipefail
export HOME
HOME=$(mktemp -d)
name=voltest-$$
cleanup(){
 ./dock stop "$name" || return
 sudo -n umount "$HOME/.local/share/dock/w/$name/vol" || return
 docker volume rm "dock-local-$(id -u)-$name"
 rm -rf -- "$HOME"
}
trap cleanup EXIT
./dock create "$name" --storage volume
./dock -w "$name" run touch keep
./dock -w "$name" run python -m pip --version
./dock stop "$name"
./dock -w "$name" snapshot baseline
./dock up "$name"
./dock -w "$name" run rm keep
./dock stop "$name"
./dock -w "$name" restore baseline
./dock up "$name"
./dock -w "$name" run test -f keep
echo 'Volume smoke passed'
