package main

import (
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

// Only completed snapshots are visible. Never copy the live home or its
// host-side recovery command. Refuse ambiguous choices, including backups.
func forkSnapshot(base string, args []string) error {
	if (len(args) != 2 && (len(args) != 4 || args[2] != "--snapshot" || !validName.MatchString(args[3]))) ||
		!validName.MatchString(args[0]) || !validName.MatchString(args[1]) || args[1] == defaultName || args[0] == args[1] {
		return errors.New("use dock fork SRC NEW [--snapshot NAME]")
	}
	parent := filepath.Join(base, "w")
	if err := privateDir(parent, true); err != nil {
		return err
	}
	source := filepath.Dir(workspaceFor(base, args[0]).dir)
	if err := privateDir(source, false); err != nil {
		return err
	}
	store := filepath.Join(source, "snapshots")
	if err := privateDir(store, false); err != nil {
		return fmt.Errorf("save a snapshot of %s first: %w", args[0], err)
	}
	var name string
	if len(args) == 4 {
		name = args[3]
	} else {
		items, err := os.ReadDir(store)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.IsDir() && validName.MatchString(item.Name()) {
				if name != "" {
					return errors.New("multiple snapshots: choose --snapshot NAME")
				}
				name = item.Name()
			}
		}
		if name == "" {
			return errors.New("save a snapshot first")
		}
	}
	src := filepath.Join(store, name)
	if err := privateDir(src, false); err != nil {
		return err
	}
	cfg, err := loadLimits(source)
	if err != nil {
		return err
	}
	// Storage identifiers belong to the source. Carry policy, never backing files.
	cfg = limits{CPUs: cfg.CPUs, Memory: cfg.Memory, Pids: cfg.Pids, Disk: cfg.Disk, Allow: cfg.Allow}
	target := filepath.Join(parent, args[1])
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		return errors.New("destination already exists or is inaccessible")
	}
	stage, err := os.MkdirTemp(parent, ".fork-")
	if err != nil {
		return err
	}
	clean := true
	defer func() {
		if clean {
			_ = os.RemoveAll(stage)
		}
	}()
	w := workspace{dir: filepath.Join(stage, "workspace")}
	if cfg.Disk == 0 {
		if err = copySnapshot(src, w.dir); err != nil {
			return err
		}
		if err = writeLimits(stage, cfg); err != nil {
			return err
		}
	} else {
		if err = w.saveLimits(cfg, src); err != nil {
			return err
		}
		clean = false
		saved, err := loadLimits(stage)
		if err != nil {
			return err
		}
		dir := filepath.Join(stage, saved.Volume)
		if err = terminal("umount", dir); err != nil {
			return err
		}
		final := filepath.Join(target, saved.Volume)
		if err = changeQuota(dir, final); err != nil {
			return err
		}
		defer func() {
			if clean {
				if e := changeQuota(final, ""); e != nil {
					fmt.Fprintln(os.Stderr, "quota cleanup:", e)
				}
			}
		}()
		clean = true
	}
	if err = unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	clean = false
	fmt.Printf("Forked %s from %s/%s.\n", args[1], args[0], name)
	return nil
}
