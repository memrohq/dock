#!/usr/bin/env bash
# Install a published Linux release without building the host CLI.
set -euo pipefail
fail(){ echo "Dock install: $*" >&2; exit 1; }
[[ $(uname -s) == Linux && $EUID != 0 ]] || fail "Run as a non-root Linux or WSL2 user."
case $(uname -m) in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) fail "Expected amd64 or arm64." ;;
esac
version=${DOCK_VERSION:-v0.1.0-preview.3}
[[ $version =~ ^v[0-9][a-zA-Z0-9.-]*$ ]] || fail "Invalid release tag."
for tool in docker curl tar sha256sum ssh ssh-keygen; do
  command -v "$tool" >/dev/null || fail "Install $tool first."
done
[[ -z ${DOCKER_HOST:-} && -z ${DOCKER_CONTEXT:-} ]] || fail "Use local Docker."
[[ $(docker context inspect --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]] || fail "Use the local system Docker daemon."
runtimes(){ docker info --format '{{range $k, $v := .Runtimes}}{{$k}} {{end}}'; }
available=$(runtimes) || fail "Enable Docker access for this user."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cd "$tmp"
bundle=dock-linux-$arch
base=https://github.com/memrohq/dock/releases/download/$version
for suffix in tar.gz tar.gz.sha256; do
  curl --proto '=https' -fsSL "$base/$bundle.$suffix" -o "$bundle.$suffix"
done
digest=$(awk 'NR==1 {print $1}' "$bundle.tar.gz.sha256")
[[ $digest =~ ^[a-fA-F0-9]{64}$ ]] || fail "Invalid SHA256."
printf '%s  %s\n' "$digest" "$bundle.tar.gz" | sha256sum -c -
tar -xzf "$bundle.tar.gz"
if [[ " $available " != *" runsc "* ]]; then
  echo "Install gVisor, register runsc in Docker and restart Docker? Running containers can stop. [y/N]" >&2
  read -r answer </dev/tty || fail "Interactive confirmation required."
  [[ $answer == y || $answer == Y ]] || fail "Cancelled. Docker unchanged."
  if ! command -v runsc >/dev/null; then
    command -v apt-get >/dev/null || fail "Automatic gVisor install requires Debian or Ubuntu."
    sudo apt-get update
    sudo apt-get install -y ca-certificates gnupg
    curl --proto '=https' -fsSL https://gvisor.dev/archive.key | gpg --dearmor >gvisor.gpg
    sudo install -m 0644 gvisor.gpg /usr/share/keyrings/gvisor-archive-keyring.gpg
    echo "deb [arch=$arch signed-by=/usr/share/keyrings/gvisor-archive-keyring.gpg] https://storage.googleapis.com/gvisor/releases release main" |
      sudo tee /etc/apt/sources.list.d/gvisor.list >/dev/null
    sudo apt-get update
    sudo apt-get install -y runsc
  fi
  sudo runsc install
  sudo systemctl restart docker
  [[ " $(runtimes) " == *" runsc "* ]] || fail "runsc not registered."
fi
DOCK_INSTALLER=1 bash "$bundle/scripts/setup.sh"
"$bundle/dock" list
mkdir -p "$HOME/.local/bin"
install -m 0755 "$bundle/dock" "$HOME/.local/bin/dock.new.$$"
mv -f "$HOME/.local/bin/dock.new.$$" "$HOME/.local/bin/dock"
echo 'Ready. Run ~/.local/bin/dock create demo'
