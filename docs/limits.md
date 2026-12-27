# Workspace limits

```sh
dock create demo --cpus 4 --memory 8g --pids 4096 --disk 40g
dock stop demo
dock -w demo limits --memory 4g --disk 20g
dock -w demo limits
dock up demo
```

Docker and containerd default to one CPU, 1 GiB and 128 processes. Sizes
use binary m or g. Disk limits are opt-in. Without one Dock uses the
existing directory. Limits persist outside the guest and snapshots.

A disk cap uses a sparse ext4 image and a loop mount with nodev and nosuid.
Allow for filesystem overhead. Install e2fsprogs and util-linux on the Linux
host. Mounting requires sudo (use sudo -v before setup on an interactive
host). A reboot needs mount permission again. If unavailable Dock refuses
to run the guest. The filesystem remains mounted across stops. Only use
this on a trusted host with a private Dock data directory.

Changing capacity copies data to a new filesystem before switching. Allow
space for both. The original unbounded directory is kept when migrating.
Snapshots occupy additional host space outside the guest quota. A thin
image limits allocations but does not reserve space. Choose a cap below
available disk space and budget for all other workspaces.
