package main

import (
	"github.com/containerd/containerd/v2/pkg/oci"
	specs "github.com/opencontainers/runtime-spec/specs-go"
	"testing"
)

func TestLimits(t *testing.T) {
	l, err := defaults().parsed([]string{"--memory", "8g", "--cpus", "4", "--pids", "4096", "--disk", "40g"})
	if err != nil || l.Memory != 8<<30 || l.CPUs != 4 || l.Pids != 4096 || l.Disk != 40<<30 {
		t.Fatal(l, err)
	}
	l.Volume = "disk-123"
	root := t.TempDir()
	if err := writeLimits(root, l); err != nil {
		t.Fatal(err)
	}
	saved, err := loadLimits(root)
	if err != nil || saved != l {
		t.Fatal(saved, err)
	}
	w := workspace{limits: &l}
	s := &oci.Spec{Root: &specs.Root{}, Process: &specs.Process{}, Linux: &specs.Linux{Resources: &specs.LinuxResources{}}}
	if err := w.guestSpec(nil, nil, nil, s); err != nil {
		t.Fatal(err)
	}
	r := s.Linux.Resources
	if *r.Memory.Limit != 8<<30 || *r.CPU.Quota != 400000 || *r.Pids.Limit != 4096 {
		t.Fatal(r)
	}
	for _, args := range [][]string{{"--memory", "1m"}, {"--cpus", "0"}, {"--pids", "-1"}, {"--disk", "1"}, {"--disk", "0g"}, {"--disk", "18446744073709551616g"}, {"--unknown"}} {
		if _, err := l.parsed(args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestRemoveDiskLimit(t *testing.T) {
	l := defaults()
	l.Disk, l.Volume = 64<<20, "disk-123"
	got, err := l.parsed([]string{"--disk", "none"})
	if err != nil || got != defaults() {
		t.Fatal(got, err)
	}
	if _, err = l.parsed([]string{"--memory", "none"}); err == nil {
		t.Fatal("memory cannot be disabled")
	}
}

func TestQuotaEntry(t *testing.T) {
	got, err := quotaEntry("/home/a b/disk-1")
	if err != nil || got != `/home/a\040b/disk-1.ext4 /home/a\040b/disk-1 ext4 loop,user,noauto,nodev,nosuid,exec 0 0 # dock-quota` {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"relative", "/a/../b", "/a\nb", "/a#b", `/a\012b`} {
		if _, err := quotaEntry(bad); err == nil {
			t.Fatal(bad)
		}
	}
}
