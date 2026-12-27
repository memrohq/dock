# Start a coding agent

Run `dock agent create demo --type codex`. Substitute claude or gemini
for codex. The workspace needs npm registry access and user systemd for
recovery. Dock installs the pinned package in the guest and verifies its
version before enabling the supervisor. A failed install leaves the new
workspace available for inspection.

Run `dock shell demo`, then `tmux attach -t dock-agent`. Sign in at the
agent prompt. Detach with Ctrl-B then D. Dock does not accept credentials,
import host profiles or write tokens into its configuration. Provider CLIs
may save their own sessions in the guest home. Treat snapshots as private.
Use `dock -w demo agent disable` to turn off recovery.
