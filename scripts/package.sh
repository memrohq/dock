#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
arch=${1:-amd64}
case "$arch" in amd64|arm64) ;; *) echo "Expected amd64 or arm64" >&2; exit 2 ;; esac
name=dock-linux-$arch
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
root=$stage/$name
mkdir -p "$root/cmd" "$root/scripts" bin
GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -o "$root/dock" ./cmd/dock
# Both Docker and standalone BuildKit need the guest build context at init.
cp .dockerignore go.mod go.sum README.md LICENSE NOTICE SECURITY.md CONTRIBUTING.md "$root/"
mkdir -p "$root/licenses"
cp docs/GO-LICENSE.txt "$root/licenses/Go.txt"
GOOS=linux GOARCH=$arch CGO_ENABLED=0 go list -deps \
  -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/... |
  sort -u | while read -r module dir; do
    dest="$root/licenses/$module"
    mkdir -p "$dest"
    cp "$dir"/LICENSE* "$dest/"
    for notice in "$dir"/NOTICE*; do
      if [[ -f "$notice" ]]; then cp "$notice" "$dest/"; fi
    done
  done
mkdir -p "$root/docs/assets"
cp docs/assets/dock-*.svg "$root/docs/assets/"
cp -R image "$root/"
cp -R cmd/dock-init cmd/dock-sshd "$root/cmd/"
cp scripts/setup.sh "$root/scripts/"
tar -C "$stage" -czf "bin/$name.tar.gz" "$name"
cd bin
sha256sum "$name.tar.gz" > "$name.tar.gz.sha256"
