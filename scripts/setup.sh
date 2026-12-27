#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
fail() { echo "Dock setup: $*" >&2; exit 1; }
[[ $(uname -s) == Linux && $EUID != 0 ]] || fail "Use a non-root Linux or WSL2 shell."
case ${DOCK_RUNTIME:-docker} in
  docker) tools=(docker ssh ssh-keygen) ;;
  containerd) tools=(ctr buildctl ssh ssh-keygen) ;;
  *) fail "DOCK_RUNTIME must be docker or containerd." ;;
esac
if [[ -f cmd/dock/main_linux.go ]]; then
  tools+=(go)
elif [[ ! -x ./dock ]]; then
  fail "Extract the complete release archive or use a source checkout."
fi
for tool in "${tools[@]}"; do
  command -v "$tool" >/dev/null || fail "Missing $tool. See README.md for prerequisites."
done
if [[ -f cmd/dock/main_linux.go ]]; then
  go build -trimpath -o dock ./cmd/dock
fi
./dock init
[[ -n ${DOCK_INSTALLER:-} ]] || echo "Guest built. From this directory run ./dock up and then ./dock ssh."
