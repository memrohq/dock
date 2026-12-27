// Dock runs local, persistent gVisor workspaces per Linux user.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const image = "dock-local:dev"
const label = "io.memrohq.dock.local"
const usage = `dock -H HOST COMMAND   Run Dock over SSH on a Linux host
dock create NAME [--cpus N --memory 8g --pids N --disk 40g | --storage volume --allow DOMAIN,...]
dock -w NAME limits [--disk SIZE|none] [FLAGS]  Show or update limits while stopped
dock list              Show workspace status and agent configuration
dock -w NAME COMMAND   Select a workspace (default if omitted)
dock init [--browser]  Build the guest from the Dock checkout
dock up [NAME]         Start the workspace and its HTTPS proxy
dock shell [NAME]      Open a Bash terminal via the runtime
dock ssh [NAME]        Open SSH (use dock ssh -- COMMAND for default)
dock run COMMAND ...   Run a command with literal arguments
dock status [NAME]     Show container status and persistent storage
dock stop [NAME]       Stop processes and preserve files
dock snapshot NAME     Save the stopped workspace's files
dock fork SRC NEW [--snapshot NAME]  Start an independent copy
dock snapshots         List saved snapshots for this workspace
dock restore NAME      Restore files and preserve the previous home
dock agent create NAME --type claude|codex|gemini
dock agent enable CMD [ARG...]  Recover this command at user startup and dock up
dock agent disable              Disable recovery without ending live sessions`

var idPattern = regexp.MustCompile("^[a-f0-9]{64}$")

type workspace struct {
	name, dir, key string
	limits         *limits
}

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "dock:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(usage)
		return nil
	}
	if os.Getuid() == 0 {
		return errors.New("run as a non-root Linux or WSL user with local runtime access")
	}
	if len(args) >= 2 && args[0] == "agent" && args[1] == "create" {
		return createAgent(args[2:], run)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err = validateRuntime(); err != nil {
		return err
	}
	store := "dock"
	if native() {
		store = "dock-ctr"
	}
	root := filepath.Join(home, ".local", "share", store)
	if !filepath.IsAbs(root) || strings.ContainsAny(root, ",\n\r") {
		return errors.New("invalid home directory")
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	if args[0] == "fork" {
		if err := forkSnapshot(root, args[1:]); err != nil {
			return err
		}
		return run([]string{"up", args[2]})
	}
	var settings []string
	if args[0] == "create" && len(args) > 2 {
		settings = args[2:]
		args = args[:2]
		if _, err := defaults().parsed(settings); err != nil {
			return err
		}
	}
	key, args, err := selectWorkspace(args)
	if err != nil {
		return err
	}
	base := root
	w := workspaceFor(base, key)
	root = filepath.Dir(w.dir)
	if err = w.prepare(args[0] == "create"); err != nil {
		return err
	}
	l, err := loadLimits(root)
	if err != nil {
		return err
	}
	w.limits = &l
	if args[0] == "create" {
		args = []string{"up"}
	}
	if args[0] == "agent" {
		return configure(root, key, args[1:])
	}
	if args[0] == "_watch" {
		// The watch revives only an agent meant to be running: not one that exited,
		// was cancelled or needs attention, nor a workspace the person stopped.
		if _, err := os.Stat(stoppedMarker(root)); err == nil {
			return nil
		}
		if s, ok := readStatus(w.data()); ok && s.State != "running" && s.State != "restarting" {
			return nil
		}
		args[0] = "_recover"
	}
	if args[0] == "_recover" {
		if argv, err := readAgent(root); err != nil || argv == nil {
			return err
		}
	}
	if !native() {
		// Do not inherit a remote Docker context: this runtime bind mounts local files.
		if os.Getenv("DOCKER_HOST") != "" || os.Getenv("DOCKER_CONTEXT") != "" {
			return errors.New("unset DOCKER_HOST and DOCKER_CONTEXT and use local Docker")
		}
		endpoint, err := output("docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if err != nil {
			return err
		}
		if !strings.HasPrefix(endpoint, "unix://") {
			return errors.New("Dock requires a local Unix Docker socket")
		}
	}
	if args[0] == "list" && len(args) == 1 {
		return listWorkspaces(base)
	}
	if args[0] == "_proxy" && len(args) == 2 && idPattern.MatchString(args[1]) {
		return w.proxy(args[1])
	}
	if args[0] == "init" {
		target := "base"
		if len(args) == 2 && args[1] == "--browser" {
			target = "browser"
		} else if len(args) > 1 {
			return errors.New(usage)
		}
		if _, err := os.Stat("image/Dockerfile"); err != nil {
			return errors.New("run dock init in the Dock source checkout")
		}
		if native() {
			return buildNative(target)
		}
		return terminal("docker", "build", "--target", target, "-f", "image/Dockerfile", "-t", image, ".")
	}
	if len(args) > 1 && args[0] != "run" && args[0] != "ssh" && args[0] != "snapshot" && args[0] != "restore" && args[0] != "limits" {
		return errors.New(usage)
	}
	lock, err := os.OpenFile(filepath.Join(root, "control.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	l, err = loadLimits(root)
	if err != nil {
		return err
	}
	if l.Storage == "volume" && args[0] != "stop" {
		if err = w.volumeView(false); err != nil {
			return err
		}
	}
	if l.Disk != 0 && args[0] != "stop" {
		if args[0] == "limits" && len(args) > 1 {
			if err = registerLegacy(root, l, args[1:]); err != nil {
				return err
			}
		}
		if err = mountDisk(root, l); err != nil {
			return err
		}
		if err = privateDir(w.data(), false); err != nil {
			return err
		}
	}
	id, err := w.lookup()
	if err != nil {
		return err
	}
	if args[0] == "limits" {
		settings = args[1:]
	}
	if len(settings) > 0 {
		if id != "" {
			return errors.New("stop workspace before changing limits")
		}
		next, err := l.parsed(settings)
		if err != nil {
			return err
		}
		if next.Storage != l.Storage {
			if args[0] == "limits" {
				return errors.New("select storage only at creation")
			}
			if err = w.volumeView(true); err != nil {
				return err
			}
		}
		if err = w.saveLimits(next, w.data()); err != nil {
			return err
		}
		l = next
		if l.Disk != 0 {
			l, err = loadLimits(root)
			if err != nil {
				return err
			}
		}
	}
	switch args[0] {
	case "limits":
		if l.Allow != "" {
			fmt.Println("allow=" + l.Allow)
		}
		fmt.Printf("cpus=%d memory=%d pids=%d disk=%d\n", l.CPUs, l.Memory, l.Pids, l.Disk)
		return nil
	case "snapshot", "snapshots", "restore":
		return w.snapshots(args, id != "")
	case "status":
		status := "stopped"
		if id != "" {
			status = "running " + id[:12]
		}
		fmt.Println(status, "-", w.data())
		if argv, _ := readAgent(root); argv != nil && id != "" {
			if s, ok := readStatus(w.data()); ok {
				fmt.Println("agent:", s.describe(), "since", s.At)
			}
		}
		return nil
	case "up", "_recover":
		// Starting again, by hand or at startup, lifts a stop and a needs-attention state.
		_ = os.Remove(stoppedMarker(root))
		if s, ok := readStatus(w.data()); ok && s.State == "needs-attention" {
			_ = os.Remove(statusPath(w.data()))
		}
		argv, err := readAgent(root)
		if err != nil {
			return err
		}
		if args[0] == "_recover" && argv == nil {
			return nil
		}
		if id == "" {
			if err = w.start(); err != nil {
				return err
			}
			if argv != nil {
				id, err = w.lookup()
			}
		} else {
			err = w.ensureProxy(id)
		}
		if err != nil || argv == nil {
			return err
		}
		return launch(id, argv)
	case "stop":
		if err = os.WriteFile(stoppedMarker(root), nil, 0600); err != nil {
			return err
		}
		if id == "" {
			return nil
		}
		return stopGuest(id)
	case "shell", "run", "ssh":
		if id == "" {
			return errors.New("workspace is stopped. Run dock up")
		}
		if err = lock.Close(); err != nil {
			return err
		}
		if args[0] == "ssh" {
			return connectSSH(id, args[1:])
		}
		if args[0] == "shell" {
			return guestRun(id, true, "workspace-shell")
		}
		if len(args) < 2 {
			return errors.New("dock run needs a command")
		}
		return guestRun(id, false, append([]string{"workspace-shell", "-c", `exec "$@"`, "dock"}, args[1:]...)...)
	default:
		return errors.New(usage)
	}
}

func terminal(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}

func (w workspace) lookup() (string, error) {
	if native() {
		return w.nativeLookup()
	}
	id, err := output("docker", "ps", "--no-trunc", "-q", "--filter", "name=^/"+w.name+"$", "--filter", "label="+label+"="+w.name)
	if err != nil || id == "" {
		return "", err
	}
	if !idPattern.MatchString(id) {
		return "", errors.New("ambiguous container identity")
	}
	return id, nil
}

func (w workspace) start() error {
	if native() {
		id, err := w.nativeStart()
		if err != nil {
			return err
		}
		if err = w.ensureProxy(id); err != nil {
			_ = stopGuest(id)
		}
		return err
	}
	digest, err := output("docker", "image", "inspect", "--format", "{{.Id}}", image)
	if err != nil || !idPattern.MatchString(strings.TrimPrefix(digest, "sha256:")) {
		return errors.New("build the local image with dock init first")
	}
	id, err := output("docker", "run", "--rm", "-d", "--pull=never", "--name", w.name, "--label", label+"="+w.name,
		"--runtime="+dockerRuntime(), "--annotation", "dev.gvisor.flag.host-uds=open", "--network=none", "--read-only",
		"--cap-drop=ALL", "--security-opt=no-new-privileges:true", fmt.Sprintf("--pids-limit=%d", w.resources().Pids), fmt.Sprintf("--memory=%d", w.resources().Memory), fmt.Sprintf("--cpus=%d", w.resources().CPUs),
		"--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=64m", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--mount", w.dockerMount(), digest)
	if err != nil {
		return err
	}
	if !idPattern.MatchString(id) {
		return errors.New("unexpected Docker container ID")
	}
	if err = w.ensureProxy(id); err != nil {
		_ = terminal("docker", "stop", "-t", "2", id)
		return err
	}
	return nil
}

// The helper owns the proxy until the exact container exits. It has no network listener on the host.
func (w workspace) ensureProxy(id string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	rd, wr, err := os.Pipe()
	if err != nil {
		return err
	}
	defer rd.Close()
	child := exec.Command(self, "-w", w.key, "_proxy", id)
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	child.ExtraFiles = []*os.File{wr}
	err = child.Start()
	wr.Close()
	if err != nil {
		return err
	}
	defer child.Process.Release()
	rd.SetReadDeadline(time.Now().Add(12 * time.Second))
	msg, err := io.ReadAll(io.LimitReader(rd, 2048))
	if err != nil || string(msg) != "ready" {
		return fmt.Errorf("network startup failed: %s", msg)
	}
	fmt.Printf("Dock is running. Use dock ssh %s.\n", w.key)
	return nil
}
func (w workspace) proxy(id string) (err error) {
	ready := os.NewFile(3, "ready")
	if ready == nil {
		return errors.New("missing startup pipe")
	}
	defer func() {
		if err != nil {
			fmt.Fprint(ready, err)
		}
		ready.Close()
	}()
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(w.dir), "network.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		b, _ := os.ReadFile(lock.Name())
		if string(b) == id {
			fmt.Fprint(ready, "ready")
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	active, err := w.lookup()
	if err != nil {
		return fmt.Errorf("lookup during startup: %w", err)
	}
	if active != id {
		return errors.New("container exited during startup")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	p, guest, err := w.startProxy(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	tmp := filepath.Join(w.data(), filepath.Base(guest)+".link")
	if err = os.Symlink(filepath.Base(guest), tmp); err != nil {
		return err
	}
	if err = os.Rename(tmp, filepath.Join(w.data(), ".e-workspace.sock")); err != nil {
		os.Remove(tmp)
		return err
	}
	if err = lock.Truncate(0); err != nil {
		return err
	}
	if _, err = lock.WriteString(id); err != nil {
		return err
	}
	if _, err = fmt.Fprint(ready, "ready"); err != nil {
		return err
	}
	ready.Close()
	done := make(chan struct{})
	go w.observeBoard(ctx, done)
	defer func() { cancel(); <-done }()
	if native() {
		return nativeWait(ctx, id)
	}
	wait := exec.CommandContext(ctx, "docker", "wait", id)
	return wait.Run()
}
