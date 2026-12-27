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
	for name, want := range map[string]string{
		"memrohq-dock-agent-watch.service": "ExecStart=%h/.local/share/dock/recover _watch",
		"memrohq-dock-agent-watch.timer":   "OnUnitInactiveSec=1min",
	} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !strings.Contains(string(b), want) || strings.Contains(string(b), "dangerous") {
			t.Fatalf("%s: %v\n%s", name, err, b)
		}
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

func TestNamedWorkspaceWatchRunsItsOwnRecovery(t *testing.T) {
	t.Setenv("DOCK_RUNTIME", "docker")
	root := t.TempDir()
	t.Setenv("PATH", root)
	if err := os.WriteFile(filepath.Join(root, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := configure(root, "web", []string{"enable", "agent"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "memrohq-dock-agent-web-watch.service"))
	if err != nil || !strings.Contains(string(b), "ExecStart=%h/.local/share/dock/w/web/recover -w web _watch") {
		t.Fatalf("watch unit: %v\n%s", err, b)
	}
}

func TestAgentStatusDescribesTheSupervisor(t *testing.T) {
	dir := t.TempDir()
	if _, ok := readStatus(dir); ok {
		t.Fatal("status without a file")
	}
	for body, want := range map[string]string{
		`{"state":"running","attempt":0,"exit":null,"at":"t"}`:      "running",
		`{"state":"restarting","attempt":1,"exit":3,"at":"t"}`:      "restarting (attempt 2, exit 3)",
		`{"state":"needs-attention","attempt":3,"exit":3,"at":"t"}`: "needs attention (exit 3); dock up restarts it",
		`{"state":"exited","attempt":0,"exit":0,"at":"t"}`:          "exited (exit 0)",
	} {
		if err := os.WriteFile(statusPath(dir), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		s, ok := readStatus(dir)
		if !ok || s.describe() != want {
			t.Errorf("%s: got %q", body, s.describe())
		}
	}
	if err := os.WriteFile(statusPath(dir), []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readStatus(dir); ok {
		t.Fatal("accepted a damaged status")
	}
}
