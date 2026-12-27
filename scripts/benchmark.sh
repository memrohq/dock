#!/bin/bash
# Linux. Compare fresh workspaces on the same host and runtime.
set -euo pipefail
[[ ${1:-bind} == bind || $1 == volume ]] || exit 2
export HOME
HOME=$(mktemp -d)
mode=${1:-bind}
name=bench-$$
cleanup(){
 ./dock stop "$name" >/dev/null || return
 if [[ $mode == volume ]]; then
   mount="$HOME/.local/share/dock/w/$name/vol"
   if mountpoint -q "$mount"; then sudo -n umount "$mount" || return; fi
   docker volume rm "dock-local-$(id -u)-$name" >/dev/null || true
 fi
 rm -rf -- "$HOME"
}
trap cleanup EXIT
args=()
if [[ $mode == volume ]]; then args=(--storage volume); fi
./dock create "$name" "${args[@]}"
python3 - "$name" <<'PY'
import statistics, subprocess, sys, time
def run(*args):
    start = time.perf_counter()
    subprocess.run(["./dock","-w",sys.argv[1],"run",*args],check=True)
    return time.perf_counter()-start
print("first command",round(run("true"),3))
for name,script in [
 ("files", "mkdir bench; cd bench; python3 -c 'for i in range(20000): open(str(i),\"w\").close()'; cd ..; rm -rf bench"),
 ("git", "git init -q bench; cd bench; python3 -c 'for i in range(5000): open(str(i),\"w\").close()'; git add .; git -c user.name=bench -c user.email=test@example.com commit -qm init; for i in {1..20}; do git status --porcelain >/dev/null; done; cd ..; rm -rf bench")]:
    samples=[round(run("bash","-ec",script),3) for _ in range(3)]
    print(name,samples,"median",statistics.median(samples))
PY
