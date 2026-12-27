package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	runtimeoptions "github.com/containerd/containerd/api/types/runtimeoptions/v1"
	client "github.com/containerd/containerd/v2/client"
	"github.com/containerd/containerd/v2/core/containers"
	"github.com/containerd/containerd/v2/pkg/cio"
	"github.com/containerd/containerd/v2/pkg/namespaces"
	"github.com/containerd/containerd/v2/pkg/oci"
	"github.com/containerd/errdefs"
	specs "github.com/opencontainers/runtime-spec/specs-go"
)

const nativeImage = "docker.io/library/dock-local:dev"
const shim = "io.containerd.runsc.v1"

func connectNative() (*client.Client, error) {
	return client.New(address(), client.WithDefaultNamespace(namespace()), client.WithTimeout(5*time.Second))
}
func nativeContext() context.Context {
	return namespaces.WithNamespace(context.Background(), namespace())
}

func (w workspace) nativeContainer(ctx context.Context, c *client.Client) (client.Container, error) {
	items, err := c.Containers(ctx, fmt.Sprintf("labels.%q==%s", label, w.name))
	if err != nil || len(items) == 0 {
		return nil, err
	}
	if len(items) != 1 || !idPattern.MatchString(items[0].ID()) {
		return nil, errors.New("ambiguous containerd workspace")
	}
	info, err := items[0].Info(ctx)
	if err != nil {
		return nil, err
	}
	if info.Runtime.Name != shim || info.Labels[label] != w.name || info.Labels["dock.home"] != w.dir {
		return nil, errors.New("containerd workspace identity mismatch")
	}
	return items[0], nil
}

func (w workspace) nativeLookup() (string, error) {
	c, err := connectNative()
	if err != nil {
		return "", err
	}
	defer c.Close()
	ctx := nativeContext()
	item, err := w.nativeContainer(ctx, c)
	if err != nil || item == nil {
		return "", err
	}
	task, err := item.Task(ctx, nil)
	if errdefs.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	status, err := task.Status(ctx)
	if err != nil {
		return "", err
	}
	if status.Status == client.Stopped {
		return "", nil
	}
	return item.ID(), nil
}

func (w workspace) guestSpec(_ context.Context, _ oci.Client, _ *containers.Container, s *oci.Spec) error {
	s.Process.User = specs.User{UID: uint32(os.Getuid()), GID: uint32(os.Getgid())}
	s.Process.Capabilities = &specs.LinuxCapabilities{}
	s.Process.NoNewPrivileges = true
	s.Root.Readonly = true
	s.Process.Cwd = "/workspace"
	if s.Annotations == nil {
		s.Annotations = map[string]string{}
	}
	s.Annotations["dev.gvisor.flag.host-uds"] = "open"

	s.Mounts = append(s.Mounts,
		specs.Mount{Destination: "/tmp", Type: "tmpfs", Source: "tmpfs", Options: []string{"rw", "noexec", "nosuid", "nodev", "size=64m", "mode=1777"}},
		specs.Mount{Destination: "/workspace", Type: "bind", Source: w.data(), Options: []string{"bind", "rw", "nosuid", "nodev"}})
	memory, quota, period := w.resources().Memory, w.resources().CPUs*100000, uint64(100000)
	s.Linux.Resources.Memory = &specs.LinuxMemory{Limit: &memory}
	s.Linux.Resources.CPU = &specs.LinuxCPU{Quota: &quota, Period: &period}
	s.Linux.Resources.Pids = &specs.LinuxPids{Limit: new(w.resources().Pids)}
	return nil
}

func (w workspace) nativeStart() (string, error) {
	c, err := connectNative()
	if err != nil {
		return "", err
	}
	defer c.Close()
	ctx := nativeContext()
	stale, err := w.nativeContainer(ctx, c)
	if err != nil {
		return "", err
	}
	if stale != nil {
		if task, e := stale.Task(ctx, nil); e == nil {
			if _, err = task.Delete(ctx); err != nil {
				return "", err
			}
		} else if !errdefs.IsNotFound(e) {
			return "", e
		}
		if err = stale.Delete(ctx, client.WithSnapshotCleanup); err != nil {
			return "", err
		}
	}
	img, err := c.GetImage(ctx, nativeImage)
	if err != nil {
		return "", fmt.Errorf("run dock init with DOCK_RUNTIME=containerd: %w", err)
	}
	ready, err := img.IsUnpacked(ctx, "overlayfs")
	if err != nil {
		return "", err
	}
	if !ready {
		if err = img.Unpack(ctx, "overlayfs"); err != nil {
			return "", err
		}
	}
	// WithImageConfig resolves supplementary groups by mounting the guest on
	// the client. Dock always runs as a numeric UID without additional groups.
	cfg, err := img.Spec(ctx)
	if err != nil {
		return "", err
	}
	var raw [32]byte
	rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	config := filepath.Join(filepath.Dir(w.dir), "runsc.toml")
	body := "[runsc_config]\nnetwork = \"none\"\n"
	if kvmAvailable() {
		body += "platform = \"kvm\"\n"
	}
	if err = replaceFile(config, []byte(body), 0600); err != nil {
		return "", err
	}
	item, err := c.NewContainer(ctx, id, client.WithRuntime(shim, &runtimeoptions.Options{ConfigPath: config}), client.WithImage(img), client.WithSnapshotter("overlayfs"), client.WithNewSnapshot(id, img),
		client.WithContainerLabels(map[string]string{label: w.name, "dock.home": w.dir}),
		client.WithNewSpec(oci.WithEnv(cfg.Config.Env), oci.WithProcessArgs("/usr/bin/tini", "--", "/usr/local/bin/dock-init"), w.guestSpec))
	if err != nil {
		return "", err
	}
	task, err := item.NewTask(ctx, cio.NullIO)
	if err == nil {
		err = task.Start(ctx)
	}
	if err != nil {
		if task != nil {
			_, _ = task.Delete(ctx, client.WithProcessKill)
		}
		_ = item.Delete(ctx, client.WithSnapshotCleanup)
		return "", err
	}
	return id, nil
}

func nativeTask(ctx context.Context, c *client.Client, id string) (client.Container, client.Task, error) {
	item, err := c.LoadContainer(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	task, err := item.Task(ctx, nil)
	return item, task, err
}

func nativeWait(ctx context.Context, id string) error {
	c, err := connectNative()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx = namespaces.WithNamespace(ctx, namespace())
	_, task, err := nativeTask(ctx, c, id)
	if err != nil {
		return err
	}
	done, err := task.Wait(ctx)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case exit := <-done:
		return exit.Error()
	}
}

func stopGuest(id string) error {
	if !native() {
		return terminal("docker", "stop", "-t", "5", id)
	}
	c, err := connectNative()
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(nativeContext(), 20*time.Second)
	defer cancel()
	item, task, err := nativeTask(ctx, c, id)
	if err != nil {
		return err
	}
	done, err := task.Wait(ctx)
	if err != nil {
		return err
	}
	if err = task.Kill(ctx, syscall.SIGTERM); err != nil && !errdefs.IsNotFound(err) {
		return err
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if err = task.Kill(ctx, syscall.SIGKILL); err != nil && !errdefs.IsNotFound(err) {
			return err
		}
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if _, err = task.Delete(ctx); err != nil {
		return err
	}
	return item.Delete(ctx, client.WithSnapshotCleanup)
}
