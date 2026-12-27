# Use a Linux host over SSH

Install Dock and the guest on a Linux machine you control. The remote
account needs local Docker access. Put dock on PATH, in ~/.local/bin or
at ~/dock/dock. Verify the machine's SSH host key first with plain SSH.
Use a Host alias in ~/.ssh/config for a port, identity file or IPv6 host.
DOCK_SSH_CONFIG can select a different OpenSSH config.

```sh
dock -H me@builder create demo
dock -H me@builder shell demo
dock -H me@builder -w demo run git status
dock -H me@builder list
dock -H me@builder stop demo
```

The host owns the workspace, files and runtime. No local checkout is
uploaded. Commands run in the remote login directory, so run init from
that host's checkout. SSH agent forwarding is disabled. Use tmux or
agent recovery for long-running work. An attached terminal or plain run
may end on disconnect. If the link drops, check status before retrying.
