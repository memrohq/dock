//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteTransport(t *testing.T) {
	t.Setenv("DOCK_SSH_CONFIG", "")
	for _, host := range []string{"", "-o", "a b", "x\ny", "a@b@c", "x;echo"} {
		if _, err := remoteArgs(host, []string{"list"}); err == nil {
			t.Fatal(host)
		}
	}
	for _, argv := range [][]string{{"_recover"}, {"-w", "demo", "_proxy"}, {"-H", "other", "list"}} {
		if _, err := remoteArgs("host", argv); err == nil {
			t.Fatal(argv)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dock"), []byte("#!/bin/sh\nprintf '%s\\0' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"-w", "demo", "run", "printf", "a b", "'", "$HOME", "$(echo bad)", "", "a\nb"}
	opts, err := remoteArgs("user@my-vps", args)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", "-c", opts[len(opts)-1]).Output()
	if err != nil || string(out) != strings.Join(args, "\x00")+"\x00" {
		t.Fatal(err, string(out))
	}
}
