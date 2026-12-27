package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWorkspaceSelection(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		key  string
		want []string
	}{
		{[]string{"ssh"}, "default", []string{"ssh"}},
		{[]string{"ssh", "frontend"}, "frontend", []string{"ssh"}},
		{[]string{"ssh", "frontend", "pwd"}, "frontend", []string{"ssh", "pwd"}},
		{[]string{"ssh", "--", "pwd"}, "default", []string{"ssh", "pwd"}},
		{[]string{"ssh", "pwd && ls"}, "default", []string{"ssh", "pwd && ls"}},
		{[]string{"-w", "a-2", "run", "echo", "$x"}, "a-2", []string{"run", "echo", "$x"}},
		{[]string{"--workspace", "abc", "_recover"}, "abc", []string{"_recover"}},
		{[]string{"up", "backend"}, "backend", []string{"up"}},
	} {
		key, args, err := selectWorkspace(tc.in)
		if err != nil || key != tc.key || !reflect.DeepEqual(args, tc.want) {
			t.Errorf("%q: %s %q %v", tc.in, key, args, err)
		}
	}
	for _, s := range []string{"", "default", "../other", "a.b", "-h", "a/b", "A", "a\n", "a b", strings.Repeat("a", 33)} {
		if _, _, err := selectWorkspace([]string{"create", s}); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestWorkspaceRoots(t *testing.T) {
	base := t.TempDir()
	d := workspaceFor(base, "default")
	a, b := workspaceFor(base, "frontend"), workspaceFor(base, "backend")
	if d.dir != filepath.Join(base, "workspace") || strings.HasSuffix(d.name, "-default") {
		t.Fatal("changed default identity")
	}
	if a.name == b.name || a.dir == b.dir || a.name == d.name {
		t.Fatal("identity collision")
	}
	if a.prepare(false) == nil {
		t.Fatal("opened missing workspace")
	}
	if err := a.prepare(true); err != nil {
		t.Fatal(err)
	}
	if a.prepare(true) == nil {
		t.Fatal("duplicate create")
	}
	if err := os.Symlink(filepath.Dir(a.dir), filepath.Dir(b.dir)); err != nil {
		t.Fatal(err)
	}
	if b.prepare(false) == nil {
		t.Fatal("followed workspace alias")
	}
}

func TestNamedRecovery(t *testing.T) {
	t.Setenv("DOCK_RUNTIME", "docker")
	root := t.TempDir()
	t.Setenv("PATH", root)
	if err := os.WriteFile(filepath.Join(root, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := configure(root, "frontend", []string{"enable", "agent"}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(root, "memrohq-dock-agent-frontend.service"))
	if err != nil || !strings.Contains(string(body), "dock/w/frontend/recover -w frontend _recover") {
		t.Fatalf("wrong service %s %v", body, err)
	}
}
