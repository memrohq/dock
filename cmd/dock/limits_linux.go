package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type limits struct {
	CPUs    int64
	Memory  int64
	Pids    int64
	Disk    int64
	Volume  string
	Allow   string
	Storage string
}

func defaults() limits { return limits{CPUs: 1, Memory: 1 << 30, Pids: 128} }

func (w workspace) resources() limits {
	if w.limits == nil {
		return defaults()
	}
	return *w.limits
}

func (l limits) validate() error {
	if l.Allow != "" {
		if _, err := domains(l.Allow); err != nil {
			return err
		}
	}
	if l.Storage != "" && (l.Storage != "volume" || l.Disk != 0 || native()) {
		return errors.New("use --storage volume only with Docker and without --disk")
	}
	if l.CPUs < 1 || l.CPUs > 4096 || l.Pids < 1 || l.Pids > 4194304 || l.Memory < 6<<20 || l.Memory > 1<<50 || l.Disk != 0 && (l.Disk < 64<<20 || l.Disk > 1<<50) {
		return errors.New("invalid limits: use 1–4096 CPUs, 1–4194304 PIDs, at least 6m memory and 64m disk")
	}
	return nil
}
func size(s string) (int64, error) {
	if len(s) < 2 {
		return 0, errors.New("use a positive size in m or g")
	}
	n, err := strconv.ParseUint(s[:len(s)-1], 10, 32)
	shift := map[string]uint{"m": 20, "g": 30}[strings.ToLower(s[len(s)-1:])]
	if err != nil || shift == 0 || n == 0 || n > 1<<(50-shift) {
		return 0, errors.New("invalid size; use e.g. 512m or 4g")
	}
	return int64(n) << shift, nil
}
func (l limits) parsed(args []string) (limits, error) {
	f := flag.NewFlagSet("limits", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.Func("allow", "DNS allowlist", func(value string) error { _, err := domains(value); l.Allow = strings.ToLower(value); return err })
	f.StringVar(&l.Storage, "storage", l.Storage, "volume")
	f.Int64Var(&l.CPUs, "cpus", l.CPUs, "CPU count")
	f.Int64Var(&l.Pids, "pids", l.Pids, "process limit")
	for name, dest := range map[string]*int64{"disk": &l.Disk, "memory": &l.Memory} {
		f.Func(name, "size", func(s string) error {
			if name == "disk" && s == "none" {
				l.Disk = 0
				l.Volume = ""
				return nil
			}
			v, e := size(s)
			*dest = v
			return e
		})
	}
	if err := f.Parse(args); err != nil {
		return l, err
	}
	if f.NArg() != 0 {
		return l, errors.New("unexpected limit arguments")
	}
	return l, l.validate()
}
func loadLimits(root string) (limits, error) {
	l := defaults()
	b, err := os.ReadFile(filepath.Join(root, "limits.json"))
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err = json.Unmarshal(b, &l); err != nil {
		return l, err
	}
	if (l.Disk == 0) != (l.Volume == "") || l.Volume != "" && (!validName.MatchString(l.Volume) || !strings.HasPrefix(l.Volume, "disk-")) {
		return l, errors.New("invalid disk configuration")
	}
	return l, l.validate()
}
func (w workspace) data() string {
	if w.resources().Storage == "volume" {
		return filepath.Join(filepath.Dir(w.dir), "vol", "home")
	}
	if v := w.resources().Volume; v != "" {
		return filepath.Join(filepath.Dir(w.dir), v, "home")
	}
	return w.dir
}

// A separate ext4 filesystem enforces allocation limits even for mmap and
// concurrent writers. Never fall back to the uncovered host directory.
func mountDisk(root string, l limits) error {
	mount := filepath.Join(root, l.Volume)
	image := mount + ".ext4"
	info, err := os.Lstat(image)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != l.Disk {
		return errors.New("unexpected quota image")
	}
	if target, err := os.Lstat(mount); err != nil || !target.IsDir() {
		return errors.New("missing quota mount point")
	}
	if mounted, _ := output("findmnt", "-rn", "-M", mount, "-o", "SOURCE"); mounted == "" {
		if err := terminal("mount", mount); err != nil {
			return fmt.Errorf("mount quota disk (run dock limits --disk with the current size to register an existing image): %w", err)
		}
	}
	device, err := output("findmnt", "-rn", "-M", mount, "-o", "SOURCE")
	if err != nil || !strings.HasPrefix(device, "/dev/loop") {
		return errors.New("quota filesystem not mounted")
	}
	b, err := os.ReadFile(filepath.Join("/sys/class/block", filepath.Base(device), "loop/backing_file"))
	if err != nil || strings.TrimSuffix(string(b), "\n") != image {
		return errors.New("quota image mismatch")
	}
	return nil
}

func (w workspace) saveLimits(l limits, source string) error {
	root := filepath.Dir(w.dir)
	if l.Disk != w.resources().Disk || l.Disk != 0 && source != w.data() {
		if err := confirmQuota(); err != nil {
			return err
		}
		if l.Disk == 0 {
			return w.uncap(l, source)
		}
		dir, err := os.MkdirTemp(root, "disk-")
		if err != nil {
			return err
		}
		l.Volume = filepath.Base(dir)
		image := dir + ".ext4"
		committed, registered := false, false
		defer func() {
			if !committed {
				if registered {
					if err := removeQuota(dir); err != nil {
						fmt.Fprintln(os.Stderr, "quota cleanup:", err)
					}
				} else {
					_ = os.Remove(dir)
					_ = os.Remove(image)
				}
			}
		}()
		f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		err = f.Truncate(l.Disk)
		f.Close()
		if err != nil {
			return err
		}
		if err = terminal("mkfs.ext4", "-q", "-m", "0", "-E", fmt.Sprintf("root_owner=%d:%d", os.Getuid(), os.Getgid()), image); err != nil {
			return err
		}
		if err = changeQuota("", dir); err != nil {
			return err
		}
		registered = true
		if err = mountDisk(root, l); err != nil {
			return err
		}
		if err = copySnapshot(source, filepath.Join(dir, "home")); err != nil {
			return err
		}
		if err = writeLimits(root, l); err != nil {
			return err
		}
		committed = true
		if old := w.resources().Volume; old != "" {
			return removeQuota(filepath.Join(root, old))
		}
		return nil
	}
	return writeLimits(root, l)
}
func writeLimits(root string, l limits) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".limits-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if e := f.Close(); err != nil {
		return err
	} else if e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(root, "limits.json"))
}
