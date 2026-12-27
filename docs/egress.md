# Workspace egress

`dock create demo --allow github.com,registry.npmjs.org` restricts HTTPS
CONNECT to those exact names. Include every API, redirect and download
host required by your agent. Stop first, then use
`dock -w demo limits --allow none` to deny all or `--allow open` to return
to the default public-host policy. Restart with `dock up demo`.

Only port 443 is allowed. DNS results still undergo the public IP checks.
The proxy checks the CONNECT destination, not TLS content or requests
inside the tunnel. An allowed service can still receive uploads.
Restricted workspaces log rejected destinations in denied.log beside
limits.json outside the guest, retaining one rotated 1 MiB file.
