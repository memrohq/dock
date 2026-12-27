#!/usr/bin/env bash
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export HOME="$tmp" PATH="$tmp:$PATH"
cat >"$tmp/docker" <<'END'
#!/bin/bash
case "$1" in context) echo unix:///var/run/docker.sock ;; info) echo runsc ;; *) exit 1 ;; esac
END
cat >"$tmp/curl" <<'END'
#!/bin/bash
out=${!#}
if [[ $out == *.sha256 ]]; then
  sha256sum "${out%.sha256}" >"$out"
  if [[ -n ${BAD:-} ]]; then echo bad >>"${out%.sha256}"; fi
else
  dir=${out%.tar.gz}
  mkdir -p "$dir/scripts"
  printf '#!/bin/bash\nexit 0\n' >"$dir/scripts/setup.sh"
  cp /bin/true "$dir/dock"
  tar -czf "$out" "$dir"
fi
END
chmod +x "$tmp/docker" "$tmp/curl"
if BAD=1 bash scripts/install.sh; then exit 1; fi
[[ ! -e "$HOME/.local/bin/dock" ]]
bash scripts/install.sh
"$HOME/.local/bin/dock" list
