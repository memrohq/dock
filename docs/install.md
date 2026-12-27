# Install Dock

## Linux and WSL2

On Ubuntu or Debian (including WSL2 with systemd), with curl, OpenSSH and
access to local Docker:

```sh
curl -fsSL https://raw.githubusercontent.com/memrohq/dock/main/scripts/install.sh | bash
```

The installer downloads the release bundle, checks its SHA-256, asks before
installing gVisor or restarting Docker, builds the guest and installs
`~/.local/bin/dock`. `DOCK_VERSION` picks another release tag. The checksum
checks the download, not who published it.

## macOS

```sh
brew tap memrohq/dock https://github.com/memrohq/dock
brew install memrohq/dock/dock
dock setup
```

The formula installs Lima and builds the Mac CLI. `dock setup` creates the
Lima VM with Docker and gVisor; it runs outside Homebrew because creating a
VM takes a few minutes and needs your home directory.

## Publishing a release (maintainers)

1. Bump `version` in `scripts/install.sh`, merge, then push a tag such as
   `v0.1.0-preview.2`. CI builds the Linux bundles into a draft release;
   check it and publish it.
2. Get the source archive's SHA-256:
   `curl -fsSL https://github.com/memrohq/dock/archive/refs/tags/TAG.tar.gz | shasum -a 256`
3. Run `ruby scripts/homebrew.rb TAG SHA256 > Formula/dock.rb` and merge it.
