# Install Dock

After the installer is published, run this on Linux or WSL2:

```sh
curl -fsSL https://raw.githubusercontent.com/memrohq/dock/main/scripts/install.sh | bash
```

For Ubuntu or Debian (including WSL2 with systemd), start with curl,
OpenSSH and access to local Docker. Run from the release checkout:

```sh
bash scripts/install.sh
```

The installer checks the release checksum, asks before changing or
restarting Docker, builds the guest and installs ~/.local/bin/dock.
DOCK_VERSION overrides the preview tag. The checksum checks transfer
integrity, not publisher identity.

For macOS the tap command after publishing is
`brew install memrohq/tap/dock`. The formula installs Lima. Then run
`dock setup` outside Homebrew to provision the VM. To publish, select a public tag containing these scripts,
verify the source archive SHA-256 and run
`ruby scripts/homebrew.rb TAG SHA256 > Formula/dock.rb` in a checkout
with the tap destination. Review and publish it in memrohq/homebrew-tap.
Do not point the formula at private source.
