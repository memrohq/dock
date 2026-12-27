#!/bin/bash
# Dock on macOS: a Lima VM runs Docker with gVisor (which needs Linux), and
# ./dock on the Mac passes every command to Dock inside it.
set -euo pipefail
cd "$(dirname "$0")/.."
fail() { echo "Dock setup: $*" >&2; exit 1; }
[[ $(uname -s) == Darwin ]] || fail "This script is for macOS; on Linux or WSL2 run scripts/setup.sh."
command -v limactl >/dev/null || fail "Install Lima first: brew install lima"
[[ -x ${DOCK_PREBUILT:-} ]] || command -v go >/dev/null || fail "Install Go 1.26+ first: brew install go"
vm=${DOCK_LIMA_INSTANCE:-dock}
# Each checkout can keep its own copy in the VM: DOCK_VM_DIR=dock-codex.
dir=${DOCK_VM_DIR:-dock}
[[ $dir =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ ]] || fail "DOCK_VM_DIR must be a plain folder name."
if ! limactl list --quiet 2>/dev/null | grep -qx "$vm"; then
  echo "Creating the $vm VM (Ubuntu, Docker and gVisor; the first time takes a few minutes)..."
  limactl create --name "$vm" --tty=false scripts/lima/dock.yaml
fi
[[ $(limactl list --format '{{.Status}}' "$vm") == Running ]] || limactl start --tty=false "$vm"
# The VM's user services (agent recovery) started before provisioning added the
# docker group, so restart the VM once to give them Docker access.
if ! limactl shell "$vm" -- bash -c 'grep -qw "$(getent group docker | cut -d: -f3)" /proc/$(pgrep -u "$(id -u)" -x systemd | head -1)/status'; then
  echo "Restarting the $vm VM once so agent recovery can use Docker..."
  limactl stop "$vm" && limactl start --tty=false "$vm"
fi
echo "Copying Dock into the VM..."
# Dock keeps workspaces on the VM's own disk; its source goes in ~/$dir there.
if [[ -n ${DOCK_PREBUILT:-} ]]; then
  tar -cf - cmd internal scripts image go.mod go.sum .dockerignore
else
  git ls-files -z --cached --others --exclude-standard | tar --null -T - -cf -
fi |
  limactl shell "$vm" -- bash -c 'rm -rf ~/"$1.new" && mkdir ~/"$1.new" && tar -C ~/"$1.new" -xf - && rm -rf ~/"$1" && mv ~/"$1.new" ~/"$1"' dock "$dir"
# A new login so the docker group applies.
limactl shell "$vm" -- sg docker -c "cd ~/$dir && bash scripts/setup.sh"
if [[ -z ${DOCK_PREBUILT:-} ]]; then
  go build -trimpath -ldflags "-X main.vmDir=$dir" -o dock ./cmd/dock
else
  "$DOCK_PREBUILT" list
fi
# If Memro's coordinator runs on this Mac, let Dock in the VM report agents to
# it (docs/board.md). Only the fields Dock needs go in, in a private file.
mac_board=$(python3 - 2>/dev/null <<'PY' || true
import json, os
c = json.load(open(os.path.join(os.environ.get("MEMRO_HOME") or os.path.expanduser("~"), ".memro", "local.json")))
if c.get("enabled") and c.get("port") and c.get("token") and c.get("machine_id"):
    print(json.dumps({k: c[k] for k in ("enabled", "port", "token", "machine_id")}))
PY
)
if [[ -n $mac_board ]]; then
  printf '%s\n' "$mac_board" | limactl shell "$vm" -- bash -c 'umask 077 && mkdir -p ~/.memro && cat > ~/.memro/dock-mac.json.new && mv ~/.memro/dock-mac.json.new ~/.memro/dock-mac.json'
  echo "Dock agents will show on the Memro board of this Mac."
else
  limactl shell "$vm" -- rm -f .memro/dock-mac.json
fi
echo "Ready. From this directory run ./dock create demo and then ./dock ssh demo."
