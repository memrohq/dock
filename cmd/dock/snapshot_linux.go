package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Called under control.lock so neither dock up nor the recovery service can
// start the container while we copy or exchange its persistent home.
func (w workspace) snapshots(args []string, running bool) error {
	list := args[0] == "snapshots"
	if (list && len(args) != 1) || (!list && (len(args) != 2 || !validName.MatchString(args[1]))) {
		return errors.New("use snapshots, snapshot NAME or restore NAME (1-32 lowercase letters, digits or hyphens starting with a letter)")
	}
	if !list && running {
		return fmt.Errorf("stop the workspace first with dock stop %s", w.key)
	}
	store := filepath.Join(filepath.Dir(w.dir), "snapshots")
	if err := privateDir(store, true); err != nil {
		return err
	}
	if list {
		entries, err := os.ReadDir(store)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() && validName.MatchString(entry.Name()) {
				fmt.Println(entry.Name())
			}
		}
		return nil
	}
	name := args[1]
	path := filepath.Join(store, name)
	if args[0] == "snapshot" {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("snapshot %q already exists", name)
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := copySnapshot(w.data(), path); err != nil {
			return err
		}
		fmt.Printf("Saved snapshot %s for %s.\n", name, w.key)
		return nil
	}
	if err := privateDir(path, false); err != nil {
		return fmt.Errorf("cannot restore snapshot %q: %w", name, err)
	}
	// Publish a complete independent copy first. After the single atomic
	// exchange, the same path holds the previous home, even if Dock exits.
	backup := "before-" + time.Now().UTC().Format("20060102-150405") + "-" + strings.ToLower(rand.Text()[:8])
	previous := filepath.Join(store, backup)
	if w.resources().Storage == "volume" {
		return w.restoreVolume(path, previous)
	}
	if w.resources().Disk != 0 {
		if err := copySnapshot(w.data(), previous); err != nil {
			return err
		}
		if err := w.saveLimits(w.resources(), path); err != nil {
			return err
		}
		fmt.Printf("Restored %s. Previous files saved as %s.\n", name, backup)
		return nil
	}
	if err := copySnapshot(path, previous); err != nil {
		return err
	}
	if err := unix.Renameat2(unix.AT_FDCWD, previous, unix.AT_FDCWD, w.dir, unix.RENAME_EXCHANGE); err != nil {
		return fmt.Errorf("workspace unchanged, extra copy saved as %s: %w", backup, err)
	}
	fmt.Printf("Restored %s for %s. Previous files saved as %s. Run dock up %s.\n", name, w.key, backup, w.key)
	return nil
}

func copySnapshot(src, dst string) error {
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".copy-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	// Archive mode preserves symlinks as links (including absolute guest
	// paths), hard links within the tree, modes and times. Never hard-link
	// writable workspace files to a snapshot.
	if err = terminal("cp", "-aT", "--reflink=auto", "--", src, stage); err != nil {
		return fmt.Errorf("copy snapshot: %v", err)
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if (entry.Name() == ".e-workspace.sock" && entry.Type()&os.ModeSymlink != 0) ||
			(entry.Type()&os.ModeSocket != 0 && strings.HasPrefix(entry.Name(), ".e-") && strings.HasSuffix(entry.Name(), ".sock")) {
			if err = os.Remove(filepath.Join(stage, entry.Name())); err != nil {
				return err
			}
		}
	}
	return unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
}
