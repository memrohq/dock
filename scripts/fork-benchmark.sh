#!/bin/bash
set -euo pipefail
export HOME
HOME=$(mktemp -d)
src=source-$$
dst=fork-$$
cleanup(){
 ./dock stop "$dst" || true
 ./dock stop "$src" || true
 rm -rf -- "$HOME"
}
trap cleanup EXIT
./dock create "$src"
./dock -w "$src" run bash -ec 'git init -q fixture; cd fixture; echo "{\"dependencies\":{\"is-number\":\"7.0.0\"}}" >package.json; git add .; git -c user.name=demo -c user.email=demo@example.org commit -qm init'
echo "Local clone and install in a running workspace"
time ./dock -w "$src" run bash -ec 'git clone -q fixture project; cd project; npm install --no-audit --no-fund'
./dock stop "$src"
./dock -w "$src" snapshot ready
echo "Fork and start from the prepared snapshot"
time ./dock fork "$src" "$dst"
./dock -w "$dst" run bash -ec 'cd project; node -e "require(\"is-number\")"; touch changed'
./dock up "$src"
./dock -w "$src" run test ! -e project/changed
echo "Fork isolation passed"
