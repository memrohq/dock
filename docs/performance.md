# Reproducing Dock timings

Use a dedicated Linux development machine after setup. Run
`bash scripts/benchmark.sh bind` and `bash scripts/benchmark.sh volume`.
Each uses a new workspace. The first command is one cold invocation.
Other rows are medians of three end-to-end runs including cleanup.
The Git case creates and commits 5,000 files and runs status 20 times.

M2 Mac, arm64 Ubuntu Lima guest, 4 CPUs, 6 GiB, Docker 29.1.3,
runsc without KVM. Times in seconds on 2026-12-27.

| Operation | Original bind | Warm bind | Warm volume |
| --- | ---: | ---: | ---: |
| First command | 4.302 | 0.428 | 0.374 |
| 20,000 files | 2.997 | 2.817 | 2.905 |
| Git | 4.310 | 4.482 | 4.478 |

Three warm Mac invocations of `./dock status` went from a median
0.210 s to 0.045 s through Lima's SSH master. The guest image seeds
the Python environment at its final prefix. Rebuild the image first.
The volume did not improve Git performance here. Docker still exposes
volume files through gVisor's host filesystem interface.

## Storage and KVM

Default storage remains a directory. Docker 29 with a local volume driver
supports `dock create demo --storage volume` as an opt-in alternative
to passing the host directory as the guest mount. The host still needs
a view of that volume for the proxy and atomic snapshot restores.
This uses sudo mount and chown at creation and sudo mount on first use
after reboot. Do not prune unattached volumes, including stopped homes.
Disk-capped workspaces and containerd retain the existing storage path.

When /dev/kvm is accessible, containerd requests KVM. For Docker, register
a separate runtime on a KVM host with
`sudo runsc install --runtime=runsc-kvm -- --platform=kvm`
and reload Docker during a maintenance window. Dock selects it if
registered and otherwise keeps runsc. This avoids enabling arbitrary
OCI flag overrides. No KVM or live containerd measurements were made here.
