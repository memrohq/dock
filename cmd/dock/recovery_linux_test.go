package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRecoveryOptIn(t *testing.T) {
	t.Setenv("DOCK_RUNTIME", "docker")
	root := t.TempDir()
	t.Setenv("PATH", root)
	if err := os.WriteFile(filepath.Join(root, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if args, err := readAgent(root); err != nil || args != nil {
		t.Fatalf("unexpected default: %q %v", args, err)
	}
	args := []string{"agent", "--message", "$(echo dangerous) * %h", "a\nb", ""}
	if err := configure(root, defaultName, append([]string{"enable"}, args...)); err != nil {
		t.Fatal(err)
	}
	got, err := readAgent(root)
	if err != nil || !reflect.DeepEqual(got, args) {
		t.Fatalf("argument round trip: %q %v", got, err)
	}
	for _, name := range []string{"agent.json", "recover", serviceName} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("expected private %s", name)
		}
	}
	b, err := os.ReadFile(filepath.Join(root, serviceName))
	if err != nil || strings.Contains(string(b), "dangerous") {
		t.Fatal("agent data in unit")
	}
	if configure(root, defaultName, []string{"enable", "another"}) == nil {
		t.Fatal("overwrote existing command")
	}
	if err := configure(root, defaultName, []string{"disable"}); err != nil {
		t.Fatal(err)
	}
	if got, err := readAgent(root); err != nil || got != nil {
		t.Fatal("still configured")
	}
}

func TestInvalidAgentConfig(t *testing.T) {
	root := t.TempDir()
	for _, s := range []string{"", "null", "[]", `[""]`, `{"command":"foo"}`} {
		if err := replaceFile(filepath.Join(root, "agent.json"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readAgent(root); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
