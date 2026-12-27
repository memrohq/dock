package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Keep each record unambiguous even for a caller-supplied HOME. user implies
// noexec, so explicitly allow programs installed in the guest home.
func quotaEntry(dir string) (string, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || strings.ContainsAny(dir, "#\\\r\n\v\f") {
		return "", errors.New("unsupported quota mount path")
	}
	p := strings.NewReplacer(" ", `\040`, "\t", `\011`).Replace(dir)
	return p + ".ext4 " + p + " ext4 loop,user,noauto,nodev,nosuid,exec 0 0 # dock-quota", nil
}

// Only configuration commands may authorize changes. Recovery never prompts.
func confirmQuota() error {
	if os.Getenv("DOCK_CONFIRM_DISK") == "1" {
		return nil
	}
	fmt.Fprint(os.Stderr, "Update /etc/fstab with sudo for this workspace's quota image (user,noauto,nodev,nosuid)? [y/N] ")
	var answer string
	if _, err := fmt.Fscanln(os.Stdin, &answer); err != nil || !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return errors.New("disk setup cancelled")
	}
	return nil
}

// Serialize Dock writers across workspaces. Pass records as data, preserve
// unrelated lines and metadata, and publish with a same-directory rename.
const editQuotaTable = `
set -eu
test -f /etc/fstab && test ! -L /etc/fstab || exit 1
tmp=$(mktemp /etc/.dock-fstab.XXXXXXXX)
trap 'rm -f "$tmp"' EXIT
cp -p /etc/fstab "$tmp"
if [ -n "$1" ]; then
 grep -Fvx -- "$1" /etc/fstab >"$tmp" || test "$?" = 1
fi
if [ -n "$2" ] && ! grep -Fxq -- "$2" "$tmp"; then
 if [ -s "$tmp" ] && [ -n "$(tail -c1 "$tmp")" ]; then printf '\n' >>"$tmp"; fi
 printf '%s\n' "$2" >>"$tmp"
fi
mv -f "$tmp" /etc/fstab
`

func changeQuota(oldDir, newDir string) error {
	var rows [2]string
	for i, d := range []string{oldDir, newDir} {
		if d != "" {
			row, err := quotaEntry(d)
			if err != nil {
				return err
			}
			rows[i] = row
		}
	}
	return terminal("sudo", "flock", "/run/dock-quota.lock", "/bin/sh", "-ec", editQuotaTable, "dock", rows[0], rows[1])
}

func removeQuota(dir string) error {
	if mounted, _ := output("findmnt", "-rn", "-M", dir, "-o", "SOURCE"); mounted != "" {
		if err := terminal("umount", dir); err != nil {
			// An image mounted by a pre-registration Dock belongs to root.
			if err = terminal("sudo", "umount", dir); err != nil {
				return err
			}
		}
	}
	if err := changeQuota(dir, ""); err != nil {
		return err
	}
	if err := os.Remove(dir); err != nil {
		return err
	}
	return os.Remove(dir + ".ext4")
}

func (w workspace) uncap(l limits, source string) error {
	root := filepath.Dir(w.dir)
	stage, err := os.MkdirTemp(root, ".uncap-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	next := filepath.Join(stage, "workspace")
	if err = copySnapshot(source, next); err != nil {
		return err
	}
	// w.dir may still contain the pre-quota home. Keep it until publication.
	if err = unix.Renameat2(unix.AT_FDCWD, next, unix.AT_FDCWD, w.dir, unix.RENAME_EXCHANGE); err != nil {
		return err
	}
	if err = writeLimits(root, l); err != nil {
		return err
	}
	return removeQuota(filepath.Join(root, w.resources().Volume))
}

// Existing pre-registration images can be enrolled by repeating --disk.
func registerLegacy(root string, l limits, args []string) error {
	if _, err := l.parsed(args); err != nil {
		return err
	}
	dir := filepath.Join(root, l.Volume)
	row, err := quotaEntry(dir)
	if err != nil {
		return err
	}
	table, err := os.ReadFile("/etc/fstab")
	if err != nil {
		return err
	}
	if strings.Contains("\n"+string(table)+"\n", "\n"+row+"\n") {
		return nil
	}
	if err = confirmQuota(); err != nil {
		return err
	}
	return changeQuota("", dir)
}
