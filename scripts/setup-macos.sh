#!/bin/bash
# Dock on macOS: a Lima VM runs Docker with gVisor (which needs Linux), and
# ./dock on the Mac passes every command to Dock inside it.
set -euo pipefail
cd "$(dirname "$0")/.."
fail() { echo "Dock setup: $*" >&2; exit 1; }
[[ $(uname -s) == Darwin ]] || fail "This script is for macOS; on Linux or WSL2 run scripts/setup.sh."
command -v limactl >/dev/null || fail "Install Lima first: brew install lima"
command -v go >/dev/null || fail "Install Go 1.26+ first: brew install go"
vm=${DOCK_LIMA_INSTANCE:-dock}
if ! limactl list --quiet 2>/dev/null | grep -qx "$vm"; then
  echo "Creating the $vm VM (Ubuntu, Docker and gVisor; the first time takes a few minutes)..."
  limactl create --name "$vm" --tty=false scripts/lima/dock.yaml
fi
[[ $(limactl list --format '{{.Status}}' "$vm") == Running ]] || limactl start --tty=false "$vm"
echo "Copying Dock into the VM..."
# Dock keeps workspaces on the VM's own disk; its source goes in ~/dock there.
git ls-files -z --cached --others --exclude-standard | tar --null -T - -cf - |
  limactl shell "$vm" -- bash -c 'rm -rf ~/dock.new && mkdir ~/dock.new && tar -C ~/dock.new -xf - && rm -rf ~/dock && mv ~/dock.new ~/dock'
# A new login so the docker group applies.
limactl shell "$vm" -- sg docker -c 'cd ~/dock && bash scripts/setup.sh'
go build -trimpath -o dock ./cmd/dock
echo "Ready. From this directory run ./dock create demo and then ./dock ssh demo."
