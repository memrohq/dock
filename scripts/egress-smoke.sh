#!/bin/bash
set -euo pipefail
export HOME
HOME=$(mktemp -d)
trap './dock stop policy && rm -rf "$HOME"' EXIT
./dock create policy --allow registry.npmjs.org
./dock -w policy run curl -fsS -o /dev/null https://registry.npmjs.org/is-number
if ./dock -w policy run curl -fsS https://github.com; then exit 1; fi
grep -q github.com "$HOME/.local/share/dock/w/policy/denied.log"
./dock stop policy
./dock -w policy limits --allow none
./dock up policy
if ./dock -w policy run curl -fsS https://registry.npmjs.org; then exit 1; fi
echo 'Egress policy passed'
