package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotRoundTrip(t *testing.T) {
	base := t.TempDir()
	w := workspaceFor(base, "demo")
	if err := w.prepare(true); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(w.dir, "tool")
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	assertValue := func(path, want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
	save := func(cmd, name string) {
		t.Helper()
		if err := w.snapshots([]string{cmd, name}, false); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	if err := os.Symlink("/workspace/tool", filepath.Join(w.dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".e-stale.sock", filepath.Join(w.dir, ".e-workspace.sock")); err != nil {
		t.Fatal(err)
	}
	save("snapshot", "release")
	write("second")
	if w.snapshots([]string{"snapshot", "release"}, false) == nil {
		t.Fatal("overwrote existing snapshot")
	}
	save("restore", "release")
	assertValue(file, "first")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("lost executable permissions")
	}
	if link, err := os.Readlink(filepath.Join(w.dir, "link")); err != nil || link != "/workspace/tool" {
		t.Fatal("lost symlink")
	}
	if _, err := os.Lstat(filepath.Join(w.dir, ".e-workspace.sock")); !os.IsNotExist(err) {
		t.Fatal("copied proxy link")
	}
	store := filepath.Join(filepath.Dir(w.dir), "snapshots")
	backups, err := filepath.Glob(filepath.Join(store, "before-*"))
	if err != nil || len(backups) != 1 {
		t.Fatal("missing automatic backup")
	}
	write("third")
	assertValue(filepath.Join(store, "release", "tool"), "first")
	save("restore", filepath.Base(backups[0]))
	assertValue(file, "second")
	other := workspaceFor(base, "other")
	if err := other.prepare(true); err != nil {
		t.Fatal(err)
	}
	if other.snapshots([]string{"restore", "release"}, false) == nil {
		t.Fatal("restored another workspace")
	}
}

func TestSnapshotRejectsUnsafeOperations(t *testing.T) {
	w := workspaceFor(t.TempDir(), "default")
	if err := w.prepare(false); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"snapshot", "restore"} {
		for _, name := range []string{"../escape", "", strings.Repeat("z", 33), "/tmp", "a/b"} {
			if w.snapshots([]string{op, name}, false) == nil {
				t.Errorf("accepted %s %q", op, name)
			}
		}
		if w.snapshots([]string{op, "baseline"}, true) == nil {
			t.Errorf("%s on running workspace", op)
		}
	}
	store := filepath.Join(filepath.Dir(w.dir), "snapshots")
	if err := os.Mkdir(store, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(w.dir, filepath.Join(store, "alias")); err != nil {
		t.Fatal(err)
	}
	if w.snapshots([]string{"restore", "alias"}, false) == nil {
		t.Fatal("followed snapshot symlink")
	}
	if err := os.Mkdir(filepath.Join(store, "broken"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if w.snapshots([]string{"restore", "broken"}, false) == nil {
		t.Fatal("ignored failed copy")
	}
	entries, err := os.ReadDir(store)
	if err != nil || len(entries) != 2 {
		t.Fatal("failed copy left a partial snapshot")
	}
}
