// On macOS, Dock runs inside a Lima VM (gVisor needs Linux); this command
// passes everything to Dock there. scripts/setup-macos.sh creates the VM.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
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
	vm := os.Getenv("DOCK_LIMA_INSTANCE")
	if vm == "" {
		vm = "dock"
	}
	if _, err := exec.LookPath("limactl"); err != nil {
		return errors.New("Dock on macOS needs Lima: brew install lima, then bash scripts/setup-macos.sh")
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
	script := `cd ~/dock && exec sg docker -c "$(printf '%q ' ./dock "$@")"`
	cmd := exec.Command("limactl", append([]string{"shell", vm, "--", "bash", "-c", script, "dock"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
