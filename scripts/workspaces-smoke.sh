#!/usr/bin/env bash
# Run with a built image and systemd --user. Only touch fresh test names.
set -euo pipefail
prefix=docktest-$(date +%s)-$$
a=$prefix-a
b=$prefix-b
parent=$HOME/.local/share/dock/w
test ! -e "$parent/$a" && test ! -e "$parent/$b"
created=()
enabled=()
cleanup() {
  for n in "${enabled[@]}"; do
    systemctl --user stop "memrohq-dock-agent-$n.service" || return 1
    ./dock -w "$n" agent disable || return 1
  done
  for n in "${created[@]}"; do
    ./dock stop "$n" || return 1
    # Retain fixtures for inspection outside the workspace registry.
    dest=$(mktemp -d "$HOME/.local/share/dock/test.XXXXXXXX")
    mv -- "$parent/$n" "$dest/"
    echo "Test files retained in $dest"
  done
}
trap cleanup EXIT
for n in "$a" "$b"; do
  ./dock create "$n"
  created+=("$n")
  ./dock -w "$n" agent enable bash -c 'echo "$1" >> agent-name; exec sleep 300' dock "$n"
  enabled+=("$n")
  systemctl --user start "memrohq-dock-agent-$n.service"
  ./dock up "$n"
  [[ $(./dock ssh "$n" 'cat agent-name') == "$n" ]]
done
./dock list
./dock -w "$a" run npm install -g is-number@7.0.0 --fetch-retries=1
./dock ssh "$b" 'test ! -d .local/lib/node_modules/is-number && curl -fsS -o /dev/null https://registry.npmjs.org/is-number'
./dock stop "$a"
./dock ssh "$b" 'tmux has-session -t =dock-agent'
systemctl --user restart "memrohq-dock-agent-$a.service"
./dock ssh "$a" 'test -d .local/lib/node_modules/is-number'
[[ $(./dock ssh "$a" 'cat agent-name') == "$a"$'\n'"$a" ]]
[[ $(./dock ssh "$b" 'cat agent-name') == "$b" ]]
echo 'Named workspace smoke test passed'
