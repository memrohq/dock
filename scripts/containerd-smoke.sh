#!/usr/bin/env bash
# Requires a local containerd, runsc shim, BuildKit and a built Dock CLI.
set -euo pipefail
export DOCK_RUNTIME=containerd
export DOCKER_HOST=unix:///nonexistent/dock-smoke.sock
# Detect accidental Docker CLI calls even when a Docker daemon is available.
tools=$(mktemp -d)
export PATH="$tools:$PATH"
export DOCK_TEST_SENTINEL="$tools/docker-used"
printf '%s\n' '#!/bin/sh' 'touch "$DOCK_TEST_SENTINEL"' 'exit 99' > "$tools/docker"
chmod +x "$tools/docker"
./dock init
name=ctcheck-$(date +%s)-$$
./dock create "$name"
trap './dock stop "$name"' EXIT
./dock up "$name"
./dock list
./dock ssh "$name" 'test "$(id -u)" != 0 && test ! -S /var/run/docker.sock && test ! -S /run/containerd/containerd.sock'
./dock -w "$name" run npm install -g is-number@7.0.0 --fetch-retries=1
./dock -w "$name" run tmux new-session -d -s demo "sleep 300"
./dock ssh "$name" 'tmux has-session -t demo'
./dock stop "$name"
./dock -w "$name" snapshot baseline
./dock up "$name"
./dock ssh "$name" 'test -d .local/lib/node_modules/is-number'
./dock stop "$name"
trap - EXIT
test ! -e "$DOCK_TEST_SENTINEL"
echo 'Dock containerd smoke test passed'
