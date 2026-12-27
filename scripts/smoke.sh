#!/usr/bin/env bash
# Run from a trusted checkout on a dedicated Linux development host.
set -euo pipefail
go build -o dock ./cmd/dock
[[ $(./dock status) == stopped* ]] || { echo "Dock already running" >&2; exit 1; }
export HOME
HOME=$(mktemp -d)
echo "Temporary Dock home: $HOME"
./dock init
./dock up
trap './dock stop' EXIT
./dock up
[[ $(./dock run printf '%s' 'a $b *') == 'a $b *' ]]
./dock ssh 'test "$HOME" = /workspace && test "$(id -u)" != 0 && test ! -e /var/run/docker.sock'
./dock run tmux new-session -d -s demo 'sleep 300'
./dock ssh 'tmux has-session -t demo'
./dock run npm install -g is-number@7.0.0 --fetch-retries=1
./dock stop
./dock up
./dock ssh 'test -d "$HOME/.local/lib/node_modules/is-number"'
echo 'Dock smoke test passed'
