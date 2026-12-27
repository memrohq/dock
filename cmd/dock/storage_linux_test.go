package main

import (
	"strings"
	"testing"
)

func TestStorageSelection(t *testing.T) {
	t.Setenv("DOCK_RUNTIME", "docker")
	l, err := defaults().parsed([]string{"--storage", "volume"})
	w := workspace{name: "demo", dir: "/tmp/test/workspace", limits: &l}
	if err != nil || !strings.Contains(w.dockerMount(), "type=volume,source=demo,") || w.data() != "/tmp/test/vol/home" {
		t.Fatal(l, err)
	}
	if _, err = l.parsed([]string{"--disk", "2g"}); err == nil {
		t.Fatal("volume cannot silently ignore quota")
	}
	t.Setenv("DOCK_RUNTIME", "containerd")
	if l.validate() == nil {
		t.Fatal("docker volume on containerd")
	}
}
