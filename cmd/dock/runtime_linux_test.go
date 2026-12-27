package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/containerd/containerd/v2/pkg/oci"
	specs "github.com/opencontainers/runtime-spec/specs-go"
)

func TestRuntimeSelection(t *testing.T) {
	t.Setenv("DOCK_RUNTIME", "")
	if native() || validateRuntime() != nil || guestExec("id", false, "pwd")[0] != "docker" {
		t.Fatal("default runtime changed")
	}
	t.Setenv("DOCK_RUNTIME", "unexpected")
	if validateRuntime() == nil {
		t.Fatal("silently selected another runtime")
	}
	t.Setenv("DOCK_RUNTIME", "containerd")
	for _, address := range []string{"tcp://host", "/run/a;echo", "/run/%h", "/run/$HOME", "/run/a\nb", "relative"} {
		t.Setenv("DOCK_CONTAINERD_ADDRESS", address)
		if validateRuntime() == nil {
			t.Errorf("unsafe socket %q", address)
		}
	}
	t.Setenv("DOCK_CONTAINERD_ADDRESS", "/run/test.sock")
	if err := validateRuntime(); err != nil {
		t.Fatal(err)
	}
	args := guestExec("id", true, "pwd")
	if args[0] != "ctr" || !strings.Contains(strings.Join(args, " "), "--tty id pwd") {
		t.Fatalf("wrong exec %q", args)
	}
	service, body := recoveryRuntime(serviceName, unit)
	if service == serviceName || !strings.Contains(body, "DOCK_RUNTIME=containerd") || !strings.Contains(body, "DOCK_CONTAINERD_ADDRESS=/run/test.sock") || !strings.Contains(body, "/dock-ctr/recover") {
		t.Fatal(body)
	}
}

func TestNativeSpec(t *testing.T) {
	w := workspace{dir: "/private/workspace"}
	s := &oci.Spec{Root: &specs.Root{}, Process: &specs.Process{}, Linux: &specs.Linux{Resources: &specs.LinuxResources{}}}
	if err := w.guestSpec(context.Background(), nil, nil, s); err != nil {
		t.Fatal(err)
	}
	if s.Process.User.UID != uint32(os.Getuid()) || !s.Root.Readonly || !s.Process.NoNewPrivileges || len(s.Process.Capabilities.Effective) != 0 || s.Annotations["dev.gvisor.flag.host-uds"] != "open" {
		t.Fatal("invalid guest isolation")
	}
	if *s.Linux.Resources.Pids.Limit != 128 || *s.Linux.Resources.Memory.Limit != 1<<30 || *s.Linux.Resources.CPU.Quota != 100000 {
		t.Fatal("resource limits changed")
	}
	if len(s.Mounts) != 2 || s.Mounts[1].Source != w.dir || s.Mounts[1].Destination != "/workspace" {
		t.Fatal("unexpected guest mounts")
	}
}
