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
