// On macOS, Dock runs inside a Lima VM (gVisor needs Linux); this command
// passes everything to Dock there. scripts/setup-macos.sh creates the VM.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

// vmDir is the folder in the VM's home that holds this checkout's Dock.
// setup-macos.sh sets it at build time, so two checkouts never share one.
var vmDir = "dock"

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
	if len(args) == 1 && args[0] == "setup" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		exe, err = filepath.EvalSymlinks(exe)
		if err != nil {
			return err
		}
		script := filepath.Join(filepath.Dir(filepath.Dir(exe)), "libexec", "scripts", "setup-macos.sh")
		if _, err = os.Stat(script); err != nil {
			return errors.New("dock setup requires the Homebrew install. In a checkout run bash scripts/setup-macos.sh")
		}
		cmd := exec.Command("bash", script)
		cmd.Env = append(os.Environ(), "DOCK_PREBUILT="+exe)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	dir := vmDir
	if d := os.Getenv("DOCK_VM_DIR"); d != "" {
		dir = d
	}
	if !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]*$").MatchString(dir) {
		return errors.New("DOCK_VM_DIR must be a plain folder name")
	}
	vm := os.Getenv("DOCK_LIMA_INSTANCE")
	if vm == "" {
		vm = "dock"
	}
	if _, err := exec.LookPath("limactl"); err != nil {
		return errors.New("Dock on macOS needs Lima: brew install lima, then bash scripts/setup-macos.sh")
	}
	// Reuse Lima's own authenticated control socket. Never replay an SSH
	// command on failure: it may have already changed the guest.
	if regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]*$").MatchString(vm) {
		home := os.Getenv("LIMA_HOME")
		if home == "" {
			if user, e := os.UserHomeDir(); e == nil {
				home = filepath.Join(user, ".lima")
			}
		}
		config := filepath.Join(home, vm, "ssh.config")
		host := "lima-" + vm
		if filepath.IsAbs(home) && exec.Command("ssh", "-F", config, "-O", "check", host).Run() == nil {
			parts := []string{"cd ~/" + dir + " && exec ./dock"}
			for _, arg := range args {
				parts = append(parts, "'"+strings.ReplaceAll(arg, "'", "'\\''")+"'")
			}
			opts := []string{"-F", config}
			if _, e := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TIOCGETA); e == nil {
				opts = append(opts, "-t")
			}
			cmd := exec.Command("ssh", append(opts, host, strings.Join(parts, " "))...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		}
	}
	status, err := exec.Command("limactl", "list", "--format", "{{.Status}}", vm).Output()
	if err != nil || strings.TrimSpace(string(status)) == "" {
		return fmt.Errorf("no %s VM yet: run dock setup or bash scripts/setup-macos.sh in a checkout", vm)
	}
	if strings.TrimSpace(string(status)) != "Running" {
		start := exec.Command("limactl", "start", "--tty=false", vm)
		start.Stdout, start.Stderr = os.Stderr, os.Stderr
		if err := start.Run(); err != nil {
			return fmt.Errorf("start the %s VM: %w", vm, err)
		}
	}
	// sg gives the docker group even on a session opened before it was added.
	script := `cd ~/` + dir + ` && exec sg docker -c "$(printf '%q ' ./dock "$@")"`
	cmd := exec.Command("limactl", append([]string{"shell", vm, "--", "bash", "-c", script, "dock"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
