# Workspace limits

```sh
dock create demo --cpus 4 --memory 8g --pids 4096 --disk 40g
dock stop demo
dock -w demo limits --memory 4g --disk 20g
dock -w demo limits
dock -w demo limits --disk none
dock up demo
```

Docker and containerd default to one CPU, 1 GiB and 128 processes. Sizes
use binary m or g. Disk limits are opt-in. Without one Dock uses the
existing directory. Limits persist outside the guest and snapshots.

A disk cap uses a sparse ext4 image and a loop mount with nodev and nosuid.
Allow for filesystem overhead. Install e2fsprogs and util-linux on the Linux
host. Confirm the sudo prompt to register a per-image entry in /etc/fstab
when creating or replacing a disk. For unattended setup on a trusted host
set DOCK_CONFIRM_DISK=1 and arrange sudo access for setup. Older images
can be registered by repeating the existing disk size with the limits command.

The user,noauto entry permits plain mount at recovery, with exec for guest
programs. Only use this on a trusted single-user host with a private Dock
data directory. Recovery fails closed if the mount or backing file is wrong.
The filesystem remains mounted across stops. Before deleting a workspace
manually, stop it and run limits --disk none to copy the current home back
and remove the registration and image.

Changing capacity copies data to a new filesystem before switching. Allow
space for both. The original unbounded directory is kept when migrating.
Snapshots occupy additional host space outside the guest quota. A thin
image limits allocations but does not reserve space. Choose a cap below
available disk space and budget for all other workspaces.
