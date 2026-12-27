package main

import (
	"bytes"
	"os"
	"os/exec"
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

// Use a real filesystem capability probe. The same test exercises ordinary
// copies on ext4 and inspects shared extents on a reflink-capable test volume.
func TestForkCopyOnWrite(t *testing.T) {
	base := t.TempDir()
	w := workspaceFor(base, "src")
	if err := w.prepare(true); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(filepath.Dir(w.dir), "snapshots", "ready")
	if err := os.MkdirAll(snap, 0700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(snap, "data")
	data := bytes.Repeat([]byte("snapshot"), 128<<10)
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := forkSnapshot(base, []string{"src", "child"}); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(workspaceFor(base, "child").dir, "data")
	probe := filepath.Join(base, "probe")
	if exec.Command("cp", "--reflink=always", src, probe).Run() == nil {
		if out, err := exec.Command("filefrag", "-sv", probe).Output(); err == nil && bytes.Contains(out, []byte("shared")) {
			out, err = exec.Command("filefrag", "-sv", dst).Output()
			if err != nil || !bytes.Contains(out, []byte("shared")) {
				t.Fatalf("fork did not share extents: %v %s", err, out)
			}
			t.Log("verified shared extents")
		}
	}
	if err := os.WriteFile(dst, []byte("edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(src); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("snapshot changed after fork write: %v", err)
	}
}
