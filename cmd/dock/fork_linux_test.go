package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestForkIndependent(t *testing.T) {
	base := t.TempDir()
	w := workspaceFor(base, "src")
	if err := w.prepare(true); err != nil {
		t.Fatal(err)
	}
	cfg := defaults()
	cfg.Allow = "none"
	if err := writeLimits(filepath.Dir(w.dir), cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, "pkg"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.snapshots([]string{"snapshot", "ready"}, false); err != nil {
		t.Fatal(err)
	}
	if err := forkSnapshot(base, []string{"src", "new"}); err != nil {
		t.Fatal(err)
	}
	dest := workspaceFor(base, "new")
	got, err := loadLimits(filepath.Dir(dest.dir))
	if err != nil || got != cfg {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(filepath.Join(dest.dir, "pkg"), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.snapshots([]string{"snapshot", "second"}, false); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"src", "new", "--snapshot", "ready"}, {"src", "ambiguous"}, {"src", "../x"}, {"src", "default"}, {"src", "bad", "--snapshot", "../ready"}} {
		if forkSnapshot(base, args) == nil {
			t.Fatal(args)
		}
	}
	if err := forkSnapshot(base, []string{"src", "again", "--snapshot", "ready"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(workspaceFor(base, "again").dir, "pkg"))
	if err != nil || string(b) != "original" {
		t.Fatal(err, string(b))
	}
}
