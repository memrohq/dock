<picture>
  <source media="(max-width: 600px)" srcset="docs/assets/dock-banner-mobile.svg">
  <img src="docs/assets/dock-banner.svg" width="100%" alt="Dock by Memro. A workspace of its own for every coding agent. Persistent Linux workspaces on your machine, isolated with gVisor. Agents keep their files, packages and terminals, and pick up where they stopped. Linux, WSL2 and macOS.">
</picture>

<p align="center">
  <a href="#quickstart"><b>Quickstart</b></a> ·
  <a href="#how-it-works"><b>How it works</b></a> ·
  <a href="#common-commands"><b>Commands</b></a> ·
  <a href="#faq"><b>FAQ</b></a> ·
  <a href="#license"><b>License</b></a> ·
  <a href="https://github.com/memrohq/dock/releases"><b>Releases</b></a>
</p>

<p align="center">
  <img src="docs/assets/dock-badges.svg" width="386" alt="Preview · Linux, WSL2 and macOS · gVisor">
</p>

Give two coding agents the same checkout and one can change a dependency while the other is running tests. **Dock gives every coding agent a workspace of its own**: a persistent Linux workspace with separate files, packages, processes and terminals, so it picks up where it stopped. Run it on your machine, bring your own agent and connect over SSH. No Memro account required.

| When you want to… | With Dock |
| --- | --- |
| Try two approaches to the same bug | Clone the project in two workspaces and test each change independently |
| Leave an agent working while you close the terminal | Run it in tmux and reconnect while the workspace is running |
| Undo a dependency upgrade | Restore a snapshot of that workspace, including its installed packages |
| Pick up tomorrow | Start the workspace again with your files and tools in place |
| Keep an agent running | `dock agent create dev --type claude` installs it, starts it and brings it back if it stops |
| Try three ideas from one setup | `dock fork dev idea1` copies a snapshot, installed packages included |
| Keep working with the laptop closed | `dock -H me@server ...` runs the same commands on a Linux machine you own |

## How it works

<picture>
  <source media="(max-width: 600px)" srcset="docs/assets/dock-workspaces-mobile.svg">
  <img src="docs/assets/dock-workspaces.svg" width="100%" alt="Two gVisor workspaces on one machine. The frontend builds with Node while the backend runs Python tests. Each keeps its own files and packages.">
</picture>

1. **Create a workspace.** Dock starts a gVisor sandbox through Docker or the experimental containerd backend.
2. **Connect locally.** Run `./dock ssh demo` and clone your project inside `/workspace`. Dock opens no host SSH port.
3. **Come back later.** Dock stores the workspace home on your Linux filesystem. Stop the workspace to free resources and start it again when you need it.

## Quickstart

Use a **non-root Linux or WSL2 shell** on a trusted machine. In WSL2, work
under your Linux home directory. For a source build you need Git, Go 1.26+,
OpenSSH and a local Linux Docker daemon configured with
[gVisor's runsc runtime](https://gvisor.dev/docs/user_guide/quick_start/docker/).
You can also [use containerd](#standalone-containerd) or
[install from a release bundle](#linux-release-bundles) without Go on the host.

Check that Docker lists `runsc` before continuing.

```sh
docker info --format '{{json .Runtimes}}'
```

The daemon must support the `dev.gvisor.flag.host-uds=open` annotation for
the proxy socket. Dock requires a local Unix socket. Unset `DOCKER_HOST` and
`DOCKER_CONTEXT` if set. Setup builds the CLI and guest image without changing
your daemon configuration. Dock refuses to start without gVisor.

**On your host**

```sh
git clone https://github.com/memrohq/dock.git
cd dock
bash scripts/setup.sh
./dock create demo
./dock ssh demo
```

**Inside the workspace**

You start in `/workspace`. Dock gives you a fresh directory. Your host
checkout stays separate, so clone the project you want to work on here.
Try a small persistence test first.

```sh
echo "Hello from Dock" > hello.txt
exit
```

**Back on your host**

```sh
./dock stop demo
./dock up demo
./dock ssh demo 'cat hello.txt'
# Hello from Dock
```

SSH uses the runtime as a local transport, pins the guest key for each
connection and opens no listening port on the host. For a direct Bash
terminal, use `./dock shell demo`.

From VS Code on Windows, open PowerShell in this checkout and run
`wsl -- ./dock up demo` and `wsl -- ./dock ssh demo` after building in WSL.

### On macOS

gVisor needs Linux, so on a Mac Dock runs inside a small Linux VM, as it does
in WSL2 on Windows. [Lima](https://lima-vm.io) runs the VM with Apple's own
virtualization, on Apple Silicon and Intel. With Homebrew:

```sh
brew tap memrohq/dock https://github.com/memrohq/dock
brew install memrohq/dock/dock
dock setup
dock create demo
```

Or from a checkout, with Lima and Go 1.26+:

```sh
brew install lima go
git clone https://github.com/memrohq/dock.git
cd dock
bash scripts/setup-macos.sh
./dock create demo
./dock ssh demo
```

The first run creates a VM named `dock` (Ubuntu with Docker and gVisor, from
[`scripts/lima/dock.yaml`](scripts/lima/dock.yaml)) and takes a few minutes.
`./dock` on the Mac passes every command to Dock in the VM, so the commands
are the same as on Linux. Workspaces live on the VM's own disk; nothing from
your Mac is shared with them. Run the setup script again after `git pull` to
update Dock in the VM. `limactl stop dock` frees the VM's memory, and the next
`./dock` command starts it again. Set `DOCK_LIMA_INSTANCE` to use another VM name.
With two checkouts on one Mac, give each its own folder in the VM, for example
`DOCK_VM_DIR=dock-2 bash scripts/setup-macos.sh`; that checkout's `./dock` then
uses `~/dock-2` and never replaces the other copy.

## Run an agent

The quickest way is a template. It creates the workspace, installs a pinned
version of the agent's CLI, and keeps it running:

```sh
./dock agent create dev --type claude   # or codex, gemini
./dock -w dev shell                      # then: tmux attach -t dock-agent, and sign in
```

Dock never handles the agent's credentials: you sign in inside the
workspace. See [docs/templates.md](docs/templates.md).

To set one up by hand: from the host, reconnect with `./dock ssh demo`. Inside the guest, install
your preferred CLI and sign in. For example, run Claude Code in tmux.

```sh
npm install -g @anthropic-ai/claude-code
tmux new -s agent
claude
```

Press **Ctrl+B**, then **D** to detach. After reconnecting to the same
workspace, run `tmux attach -t agent`. The host and workspace must stay running.

Python uses a workspace virtual environment. Use `pip install` or
`npm install -g` for user packages. `workspace-apt install jq` extracts Debian
packages under `~/.packages` without root or package setup scripts. Packages
requiring system services or privileged installation may fail.

## Common commands

These examples use the default workspace. For a named workspace, put
`-w NAME` before the command, as in `./dock -w demo status`.

| Command | Purpose |
| --- | --- |
| `./dock status` | Show container state and host storage path |
| `./dock run git --version` | Execute literal arguments |
| `./dock ssh 'pwd && ls'` | Run a shell command |
| `./dock stop` | End processes and keep workspace files |
| `./dock up` | Start again or reconnect the proxy |
| `./dock init --browser` | Build the optional Chromium image for the next start |
| `./dock create NAME --cpus 4 --memory 8g --disk 40g` | Set a workspace's limits ([docs/limits.md](docs/limits.md)) |
| `./dock create NAME --allow github.com,registry.npmjs.org` | Allow HTTPS only to those hosts ([docs/egress.md](docs/egress.md)) |
| `./dock fork SRC NEW` | New workspace from SRC's snapshot ([docs/fork.md](docs/fork.md)) |
| `./dock -H me@server list` | Run any command on a Linux host over SSH ([docs/remote.md](docs/remote.md)) |

<details>
<summary><b>Named workspaces</b></summary>

Commands without a workspace name use `default`. Start it with `./dock up`.
To work on two projects independently, run these commands on the host.

```sh
./dock create frontend
./dock create backend
./dock list
./dock ssh frontend
# After exiting SSH
./dock -w backend run git --version
./dock stop frontend
./dock up frontend
```

Names use 1-32 lowercase ASCII letters, digits or hyphens and must start
with a letter. The name `default` is reserved. A duplicate create fails.
Each name has its own gVisor container, persistent home, package installs,
network proxy, tmux sessions and optional agent. A stopped workspace keeps
its files. Only the base image is shared. The default storage path is
`~/.local/share/dock/workspace` and named storage is `~/.local/share/dock/w/NAME/workspace`.

Use `-w NAME` before a workspace command. The commands `up`, `status`,
`stop`, `shell` and `ssh` also accept the name directly. A single word
after `ssh` selects a workspace. Use `./dock ssh -- pwd` to run a
command in default or `./dock ssh frontend pwd` to run it in frontend.
Quoted command strings containing spaces still work in default.

To configure recovery for frontend, install the agent there first, then
run `./dock -w frontend agent enable claude` and `./dock up frontend`.
Its user service is `memrohq-dock-agent-frontend.service`. Disable it with
`./dock -w frontend agent disable`. The AGENT column in `dock list` shows
whether a command is configured. Check live sessions with
`./dock -w frontend run tmux ls`.

</details>

<details>
<summary><b>Snapshots and restore</b></summary>

Snapshots save the selected workspace's persistent files, including installed
packages, dotfiles and any credentials stored in the guest home. Stop the
workspace first. This ends its running processes and tmux sessions. Other
workspaces can stay running. Avoid editing the files directly during the copy.

```sh
./dock stop frontend
./dock -w frontend snapshot baseline
./dock up frontend
# Make changes, then roll back
./dock stop frontend
./dock -w frontend snapshots
./dock -w frontend restore baseline
./dock up frontend
```

Omit `-w frontend` to use default. Snapshot names follow the workspace name
format and are unique within each workspace. Saving twice with the same name
fails. Listing works while running. Restore prints a `before-...` snapshot
name containing your previous files. To undo, stop the workspace and restore
that name. Each restore preserves the source snapshot and leaves the workspace
stopped. The next `up` uses the current guest image and agent configuration.

Snapshots are private local directories beside the workspace under
`snapshots/`. They do not cover the base image, host-side configuration,
process memory or external services. They share the same disk as the working
files. Keep separate backups for disk failure. Each snapshot and restore can
require space for a full copy. There is no automatic expiration. Dock uses
GNU cp with optional copy-on-write and Linux renameat2 for atomic directory
exchange. Use a Linux filesystem supporting these operations, such as ext4.

</details>

<details>
<summary><b>Recover an agent after restart</b></summary>

Recovery is opt-in. This example uses `demo` from the quick start. Install
and sign in to the agent there first. Choose a command that is safe to
repeat. Run these commands on the host.

```sh
./dock -w demo agent enable claude
./dock up demo
./dock ssh demo
```

Inside the guest, attach to the recovered session.

```sh
tmux attach -t dock-agent
```

Enabling installs a systemd user service and a private copy of Dock under
`~/.local/share/dock`. Re-run enable with the same arguments after upgrading Dock.
The service starts at Linux user login. For startup before login, run
`loginctl enable-linger "$USER"` on the Linux host. Lingering affects all of
your user services. The selected runtime daemon must start with the host. In WSL, systemd must be
enabled and Windows must launch the distribution first. This service cannot
start WSL or keep Windows awake.

Each service start and each `dock up` restores the workspace and launches the
saved command if the dock-agent tmux session is absent. This starts a fresh
process. Conversation or task resumption depends on the agent. Arguments are
stored in plaintext on the host, so keep secrets out of the command. The guest
supervisor retries ordinary failures, and stops after three quick failures in a
row (a run of five minutes or more resets the count). An intentional exit ends
the session until the next start. The service retries startup errors every 30
seconds.

After startup, a watch checks every minute. If the workspace or the agent's
tmux session is gone while the agent should be running, for example after the
runtime restarted or the process was killed, the watch brings it back. It
leaves alone a workspace you stopped with `./dock stop`, an agent that exited
or was cancelled, and an agent that needs attention. `./dock list` and
`./dock status demo` show the agent's state: running, restarting, exited, or
needs attention. After fixing the cause, run `./dock up demo` to start it again.

Use `systemctl --user status memrohq-dock-agent-demo.service` for startup diagnostics,
`systemctl --user list-timers memrohq-dock-agent-demo-watch.timer` for the watch
and `./dock -w demo run tmux ls` for live sessions. Run `./dock -w demo agent disable` to
prevent future launches. The current session stays alive until you end it or
run `./dock stop demo`. To change commands, disable recovery and end the old session
before enabling the new command.

</details>

## What survives a restart?

| Action | Files and user-installed packages | Running processes |
| --- | --- | --- |
| Disconnect SSH | Kept | Use tmux to keep terminal jobs running |
| Stop and start a workspace | Kept | End when stopped |
| Shut down WSL or reboot the host | Kept | End on shutdown |
| Restore a snapshot | Replaced with saved files, with an undo copy | Workspace must be stopped |

Expand **Recover an agent after restart** under [Common commands](#common-commands)
to learn how Dock can relaunch a saved command.
The agent decides whether it can resume a previous conversation.

## FAQ

### Can my agent see my host files?

Dock gives the guest a dedicated home. It does not automatically mount your host checkout, SSH keys or Docker socket. Files and credentials you put in the workspace are accessible to programs there.

### Can it download packages?

Yes, through a proxy that allows connections to public addresses on port 443. Tools must support the proxy. Public uploads are possible too.

### Does Dock work without Docker?

Yes. The [experimental containerd backend](#standalone-containerd) uses gVisor and standalone BuildKit. Docker remains the default.

### Does Dock work on macOS?

Yes, through a Linux VM: see [On macOS](#on-macos). gVisor itself needs Linux, so Dock runs inside a Lima VM on the Mac, as it does in WSL2 on Windows.

## Isolation and limits

Use a trusted host. Give an agent only the credentials and files it needs.
A program in the guest can upload data to public HTTPS endpoints.

- This preview supports multiple workspaces per Linux UID on a trusted
  local host. Anyone controlling the runtime can read the workspace.
  It is unsuitable for hosting mutually untrusted users on a shared daemon.
- `/workspace` maps to the selected workspace's storage on the host. Treat
  everything there as guest-controlled. Keep backups. Disk usage has no quota
  unless you set `--disk`.
- The root filesystem is read-only. By default the guest has one CPU, 1 GiB
  of memory, 128 processes, temporary /tmp storage and no Docker socket.
  Change the limits with `--cpus`, `--memory` and `--pids`.
- Network access uses an HTTP CONNECT proxy to public addresses on port 443.
  Private addresses and metadata endpoints are blocked. Clients must support
  proxy settings. The proxy allows 16 concurrent connections and about 5 GiB
  of combined traffic per proxy lifetime. `--allow` narrows it to named hosts.
- macOS runs Dock in a Lima VM. Remote hosts are reached over SSH; Dock
  disables agent forwarding and requires a known host key.

## Other installation options

### Linux release bundles

When a preview is available, download the archive and matching checksum from
[GitHub Releases](https://github.com/memrohq/dock/releases). Use `amd64` on
x86-64 or `arm64` on AArch64. In WSL2, extract under your Linux home. The
bundle includes the guest build context and needs no host Go installation.
Keep the extracted directory while using Dock.

```sh
sha256sum -c dock-linux-amd64.tar.gz.sha256 &&
  tar -xzf dock-linux-amd64.tar.gz &&
  cd dock-linux-amd64 &&
  bash scripts/setup.sh &&
  ./dock up &&
  ./dock ssh
```

To build locally, run `bash scripts/package.sh amd64` or substitute `arm64`.
CI uploads both bundles with checksums. Pushing a version tag starting with
`v` creates a draft prerelease for review after checks pass.

### Standalone containerd

This experimental backend works without the Docker CLI or Docker daemon.
It requires a local containerd 2.x daemon with overlayfs, its matching
`ctr` CLI, `runsc`, `containerd-shim-runsc-v1`, OpenSSH and, for source builds, Go 1.26+.
Install the [gVisor shim](https://gvisor.dev/docs/user_guide/containerd/quick_start/)
on the daemon host. For image builds, install standalone BuildKit
(`buildkitd` and `buildctl`) with the OCI worker. BuildKit is only needed while building the image.

Run as a non-root user authorized to access both local Unix sockets.
Control of a privileged daemon is effectively host administrator access.
Use a dedicated trusted host. Never expose these sockets to the guest or
make them world-writable. An account in the Docker group may still lack
access to the system containerd socket.

```sh
export DOCK_RUNTIME=containerd
# Override these defaults only for a dedicated local daemon.
export DOCK_CONTAINERD_ADDRESS=/run/containerd/containerd.sock
export BUILDKIT_HOST=unix:///run/buildkit/buildkitd.sock
bash scripts/setup.sh
./dock create demo
./dock ssh demo
./dock stop demo
```

Keep these variables in the same WSL shell. Set `DOCK_RUNTIME=docker`
to switch back. The selected backend applies to every command, including
`list`. Docker keeps its existing files. Containerd uses `~/.local/share/dock-ctr`,
namespace dock-UID and separate memrohq-dockctr-agent user services. No data
is migrated. Use one containerd endpoint per Linux account. Stop workspaces
and disable their recovery services before changing that endpoint.

Dock builds a local OCI image, imports it with ctr and creates tasks through
the containerd API. It selects io.containerd.runsc.v1 explicitly and writes
[shim configuration](https://gvisor.dev/docs/user_guide/containerd/configuration/)
outside the guest home to disable external networking. The HTTPS proxy still
uses the workspace Unix socket. SSH uses ctr exec without publishing ports.

Run `bash scripts/containerd-smoke.sh` from the checkout after building Dock.
It sets an unusable Docker endpoint, detects Docker CLI calls and checks
image creation, SSH, packages, tmux, snapshots and persistence. It leaves
the stopped test workspace for inspection.

## Development

Run `go vet ./...` and `go test ./...`. On a dedicated Linux test host with
Dock stopped, `bash scripts/smoke.sh` rebuilds the local image, uses a fresh
temporary home, downloads a test npm package and checks SSH, tmux and file
persistence. The script prints the temporary home for inspection.

On a dedicated test account with systemd and Dock stopped, run
`bash scripts/recovery-smoke.sh` to exercise the user service across container
recreation. It temporarily enables recovery and disables it on exit.

Run `bash scripts/workspaces-smoke.sh` with the built image and systemd user
manager to test concurrent workspaces, package separation, SSH and independent
recovery. It disables the test services and retains test files outside the
workspace list for inspection.

Run `bash scripts/snapshots-smoke.sh` with a built CLI and guest image to
verify package and file rollback, undo and the running-workspace guard. The
script prints the temporary home retained for inspection.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for local checks. For a security
issue, follow [SECURITY.md](SECURITY.md).

## License

Dock is licensed under [Apache 2.0](LICENSE). Release bundles include the
license texts and notices for the Go dependencies they ship. Third-party
tools and images retain their own licenses.
