#!/usr/bin/env bash
# Run on a dedicated Docker test host after dock init. Choose the filesystem
# with TMPDIR. Only the baseline overrides cp's reflink policy.
set -euo pipefail
root=$(mktemp -d "${TMPDIR:-/tmp}/d.XXXXXX")
export HOME="$root"
suffix=${root##*.}
src=s${suffix,,}
dst=d${suffix,,}
cleanup() {
  ./dock stop "$dst" >/dev/null || true
  ./dock stop "$src" >/dev/null || true
  rm -rf -- "$root"
}
trap cleanup EXIT
./dock create "$src"
./dock -w "$src" run bash -ec '
  mkdir -p project/node_modules
  cp -a /usr/local/lib/node_modules/. project/node_modules/
  # Include large, allocated assets as well as the small files from npm.
  for i in {1..16}; do
    mkdir "project/node_modules/fixture-$i"
    dd if=/dev/urandom of="project/node_modules/fixture-$i/data" bs=1M count=4 status=none
  done'
./dock stop "$src"
./dock -w "$src" snapshot ready
base=$HOME/.local/share/dock/w
modules=project/node_modules
snapshot=$base/$src/snapshots/ready/$modules
findmnt -n -T "$snapshot" -o FSTYPE
du -sh "$snapshot"
echo "Files $(find "$snapshot" -type f | wc -l)"
mkdir "$root/bin"
export REAL_CP
REAL_CP=$(command -v cp)
cat >"$root/bin/cp" <<'SH'
#!/usr/bin/env bash
set -eu
args=("$@")
if [[ $MODE == never ]]; then
  for i in "${!args[@]}"; do
    if [[ ${args[i]} == --reflink=auto ]]; then args[i]=--reflink=never; fi
  done
fi
start=$(date +%s%N)
"$REAL_CP" "${args[@]}"
echo "copy $(( ($(date +%s%N)-start)/1000000 )) ms"
SH
chmod +x "$root/bin/cp"
sample=fixture-1/data
expected=$(sha256sum <"$snapshot/$sample")
for mode in never auto auto never never auto; do
  start=$(date +%s%N)
  MODE=$mode PATH="$root/bin:$PATH" ./dock fork "$src" "$dst"
  echo "$mode fork + start $(( ($(date +%s%N)-start)/1000000 )) ms"
  fork=$base/$dst/workspace/$modules
  [[ $(sha256sum <"$fork/$sample") == "$expected" ]]
  if command -v filefrag >/dev/null; then
    filefrag -sv "$fork/$sample" | tail -n 2
  fi
  ./dock -w "$dst" run bash -ec 'echo edited >project/node_modules/fixture-1/data'
  [[ $(sha256sum <"$snapshot/$sample") == "$expected" ]]
  ./dock stop "$dst"
  rm -rf -- "$base/$dst"
done
