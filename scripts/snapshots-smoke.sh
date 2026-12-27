#!/usr/bin/env bash
# Run after building the CLI and guest image. Use a disposable named workspace.
set -euo pipefail
export HOME
HOME=$(mktemp -d)
echo "Snapshot test home: $HOME"
name=snapshot-$(date +%s)-$$
./dock create "$name"
dock_test() { ./dock -w "$name" "$@"; }
trap 'dock_test stop' EXIT
dock_test ssh 'echo original > note && npm install -g is-number@7.0.0 --fetch-retries=1'
if dock_test snapshot baseline; then exit 1; fi
dock_test stop
dock_test snapshot baseline
dock_test up
dock_test ssh 'echo modified > note && npm uninstall -g is-number && touch new-file'
if dock_test restore baseline; then exit 1; fi
dock_test stop
dock_test restore baseline
backup=$(dock_test snapshots | grep '^before-')
dock_test up
dock_test ssh 'test "$(cat note)" = original && test ! -e new-file && test -d .local/lib/node_modules/is-number && test -S .e-workspace.sock'
dock_test stop
dock_test restore "$backup"
dock_test up
dock_test ssh 'test "$(cat note)" = modified && test -e new-file && test ! -d .local/lib/node_modules/is-number'
echo 'Snapshot and undo test passed'
