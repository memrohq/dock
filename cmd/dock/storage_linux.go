package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func kvmAvailable() bool {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeDevice != 0
}

func dockerRuntime() string {
	// Docker disables runsc platform overrides. Use a separately registered
	// runtime rather than allowing arbitrary OCI flag overrides.
	if kvmAvailable() {
		if rt, err := output("docker", "info", "--format", `{{if index .Runtimes "runsc-kvm"}}yes{{end}}`); err == nil && rt == "yes" {
			return "runsc-kvm"
		}
	}
	return "runsc"
}

func (w workspace) dockerMount() string {
	if w.resources().Storage == "volume" {
		return "type=volume,source=" + w.name + ",target=/workspace,volume-nocopy,volume-subpath=home"
	}
	return "type=bind,source=" + w.data() + ",target=/workspace"
}

// The guest gets the named volume. The host needs a local view for the
// egress socket, status and snapshots, never a copy at container shutdown.
func (w workspace) volumeView(create bool) error {
	if native() {
		return errors.New("named volumes require Docker")
	}
	if create {
		if _, err := output("docker", "volume", "create", "--label", label+"="+w.dir, w.name); err != nil {
			return err
		}
	}
	desc, err := output("docker", "volume", "inspect", "--format", `{{.Driver}}:{{index .Labels "`+label+`"}}:{{.Mountpoint}}`, w.name)
	if err != nil {
		return err
	}
	prefix := "local:" + w.dir + ":"
	src := strings.TrimPrefix(desc, prefix)
	if src == desc || !filepath.IsAbs(src) || !strings.HasSuffix(src, "/volumes/"+w.name+"/_data") {
		return errors.New("unexpected volume identity")
	}
	dest := filepath.Join(filepath.Dir(w.dir), "vol")
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		if err = os.Mkdir(dest, 0700); err != nil {
			return err
		}
	}
	if fi, err := os.Lstat(dest); err != nil || !fi.IsDir() {
		return errors.New("invalid volume mountpoint")
	}
	if point, _ := output("findmnt", "-rn", "-M", dest, "-o", "TARGET"); point != "" && create {
		return errors.New("volume mount point is already occupied")
	} else if point == "" {
		if err = terminal("sudo", "-n", "mount", "--bind", src, dest); err != nil {
			return fmt.Errorf("expose volume for snapshots (requires sudo mount): %w", err)
		}
	}
	if create {
		if _, err := os.Lstat(filepath.Join(dest, "home")); !os.IsNotExist(err) {
			return errors.New("volume already contains a home")
		}
		if err = terminal("sudo", "-n", "chown", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), dest); err != nil {
			return err
		}
		if err = os.Chmod(dest, 0700); err != nil {
			return err
		}
		return copySnapshot(w.dir, filepath.Join(dest, "home"))
	}
	return privateDir(filepath.Join(dest, "home"), false)
}

func (w workspace) restoreVolume(path, previous string) error {
	if err := copySnapshot(w.data(), previous); err != nil {
		return err
	}
	stage := filepath.Join(filepath.Dir(w.data()), filepath.Base(previous))
	if err := copySnapshot(path, stage); err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	return unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, w.data(), unix.RENAME_EXCHANGE)
}
