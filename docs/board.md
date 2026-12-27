# Optional Memro board reporting

Run Memro's local coordinator on the Linux host that runs Dock. For a
remote workspace this is the remote host. For Lima it is the VM. Connecting
only the Mac client does not automatically connect the separate VM.

With a local coordinator enabled, the workspace proxy samples supervised
agents once a second and renews live cards every 30 seconds. Existing
workspaces pick up the feature on their next stop and start. Running and
restarting map to working, needs-attention maps to waiting for you and a
stop or successful exit moves the card to history. The workspace name,
state and machine identify the card. Sharing settings on the coordinator
can reduce the detail shared with other machines.

The reporter does not start Memro. It verifies the local coordinator's
nonce proof before sending an authenticated request on that connection.
No agent arguments, credentials, file contents or prompts are reported.
Set DOCK_MEMRO=off when starting the workspace to disable reporting.
When the coordinator is missing or unavailable, Dock continues locally.
A disconnected live card expires after 90 seconds. Status changes between
samples may be missed.
