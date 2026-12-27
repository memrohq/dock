#!/usr/bin/env bash
# Dedicated Linux test user only. Requires systemd --user and a built guest.
set -euo pipefail
unit=memrohq-dock-agent.service
[[ $(./dock status) == stopped* ]]
[[ ! -e "$HOME/.local/share/dock/agent.json" ]]
[[ $(systemctl --user show "$unit" -p LoadState --value) == not-found ]]
marker=$(mktemp -u dock-test.XXXXXXXX)
cleanup() {
  systemctl --user stop "$unit" || true
  ./dock agent disable
  ./dock stop
}
./dock agent enable bash -c 'echo "$2" >> "$1"; exec sleep 300' dock "$marker" 'literal $arg *'
trap cleanup EXIT
systemctl --user start "$unit"
./dock up
[[ $(./dock run cat "$marker") == 'literal $arg *' ]]
./dock stop
systemctl --user restart "$unit"
./dock run tmux has-session -t =dock-agent
[[ $(./dock run cat "$marker") == $'literal $arg *\nliteral $arg *' ]]
./dock run rm -- "$marker"
cleanup
trap - EXIT
./dock up
trap './dock stop' EXIT
if ./dock run tmux has-session -t =dock-agent 2>/dev/null; then exit 1; fi
echo 'Dock recovery test passed'
