# Fork a saved workspace

```sh
dock stop original
dock -w original snapshot ready
dock fork original experiment
dock ssh experiment
```

With multiple snapshots, select one explicitly using
`dock fork original experiment --snapshot ready`. The source can run
during the fork. The destination must be new. Dock copies the snapshot
with reflinks when supported and falls back to a full copy, then publishes
the new home atomically and starts it. If startup fails, retry with
`dock up experiment`. The source and snapshot stay independent.

The new workspace inherits the current limits and outbound policy, with
separate backing storage. Snapshots and systemd recovery units are not
cloned. Everything saved in the guest home, including installed packages
and any provider login files, is copied. Fork only within one trust boundary.

On 2026-12-27 a single run of `bash scripts/fork-benchmark.sh` on an M2
Lima guest took 1.180 s for a local Git clone and npm install of is-number
in an existing guest and 0.540 s to fork and start from its prepared
snapshot. Snapshot creation is a separate one-time cost. Network, dependency
size and filesystem support affect these timings. The script checks the
installed module and verifies that a file created in the fork stays there.

## Check copy-on-write on your host

Run `TMPDIR=/path/on/filesystem bash scripts/fork-copy-benchmark.sh` on
a dedicated Linux Docker test host after building Dock and running
`./dock init`. Use a short absolute path for Unix sockets. The script
creates a disposable workspace, copies the image's installed Node packages
and adds 64 MiB of allocated test assets. It times three full copies
(`cp --reflink=never`) and three normal forks (`--reflink=auto`) from the
same snapshot. It also edits a fork and verifies the snapshot checksum.
Install filefrag to see the shared extent flag.

Median milliseconds on 2026-12-27 in an ARM64 Lima VM with RAM-backed
loop devices, 1,997 files and 82–83 MiB of node_modules:

| Filesystem | Copy, forced full | Copy, auto | Fork and start, forced full | Fork and start, auto | Shared extents |
|---|---:|---:|---:|---:|---|
| XFS with reflinks | 183 | 109 | 343 | 287 | Yes |
| Btrfs | 385 | 183 | 548 | 348 | Yes |
| ext4 | 160 | 117 | 330 | 282 | No |

These compare copy modes on the same build. Startup includes the copy.
Timing alone cannot establish sharing. GNU cp can use different copy paths
even on ext4. Cloning requires support on the same filesystem, so forks
into separate quota images still allocate their own data.
