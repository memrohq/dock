# Reporting a security issue

Use [GitHub private vulnerability reporting](https://github.com/memrohq/dock/security/advisories/new)
for issues that could expose files, credentials, host services or another workspace.
Keep sensitive details out of public issues.

Include the Dock commit or release, Linux distribution and architecture,
runtime and gVisor versions, expected behavior and what you observed.
Remove credentials, private project files and personal information from logs.

## Preview scope

Reports against the latest preview or main are most useful. Use Dock on a
trusted machine under one Linux account. Anyone with control of the runtime
daemon can access workspace data. Keep runtime sockets private.

Workspace homes and snapshots can contain credentials. Guest programs can
upload data over public HTTPS. Use scoped credentials and keep independent
backups. See [isolation and limits](README.md#isolation-and-limits).
