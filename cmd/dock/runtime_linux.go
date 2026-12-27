package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// The socket is also used in OpenSSH ProxyCommand and systemd Environment.
// Restrict it to literal local paths, with no shell or unit expansion.
var socketPath = regexp.MustCompile("^/[A-Za-z0-9_./-]+$")

func native() bool { return os.Getenv("DOCK_RUNTIME") == "containerd" }
func address() string {
	if v := os.Getenv("DOCK_CONTAINERD_ADDRESS"); v != "" {
		return v
	}
	return "/run/containerd/containerd.sock"
}
func namespace() string { return fmt.Sprintf("dock-%d", os.Getuid()) }
func validateRuntime() error {
	switch os.Getenv("DOCK_RUNTIME") {
	case "", "docker":
		return nil
	case "containerd":
		if !socketPath.MatchString(address()) {
			return errors.New("DOCK_CONTAINERD_ADDRESS must be a local Unix socket path")
		}
		return nil
	default:
		return errors.New("DOCK_RUNTIME must be docker or containerd")
	}
}
func ctrArgs(args ...string) []string {
	return append([]string{"--address", address(), "--namespace", namespace()}, args...)
}
func guestExec(id string, tty bool, command ...string) []string {
	var args []string
	if native() {
		args = append([]string{"ctr"}, ctrArgs("tasks", "exec", "--fifo-dir", "/tmp", "--exec-id", rand.Text())...)
		if tty {
			args = append(args, "--tty")
		}
	} else {
		args = []string{"docker", "exec", "-i"}
		if tty {
			args = append(args, "-t", "-e", "TERM=xterm-256color")
		}
	}
	return append(append(args, id), command...)
}
func guestRun(id string, tty bool, command ...string) error {
	args := guestExec(id, tty, command...)
	return terminal(args[0], args[1:]...)
}

func buildNative(target string) error {
	temp, err := os.CreateTemp("", "dock-image-*.tar")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err = temp.Close(); err != nil {
		return err
	}
	if err = terminal("buildctl", "build", "--frontend", "dockerfile.v0", "--local", "context=.", "--local", "dockerfile=image", "--opt", "target="+target, "--output", "type=oci,name="+nativeImage+",dest="+temp.Name()); err != nil {
		return err
	}
	return terminal("ctr", ctrArgs("images", "import", "--no-unpack", temp.Name())...)
}

func recoveryRuntime(service, body string) (string, string) {
	if !native() {
		return service, body
	}
	service = strings.Replace(service, "memrohq-dock-", "memrohq-dockctr-", 1)
	body = strings.Replace(body, ".local/share/dock/", ".local/share/dock-ctr/", 1)
	body = strings.Replace(body, "[Service]", "[Service]\nEnvironment=DOCK_RUNTIME=containerd\nEnvironment=DOCK_CONTAINERD_ADDRESS="+address(), 1)
	return service, body
}
