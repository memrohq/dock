//go:build linux || darwin

package main

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var sshDestination = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func remoteArgs(host string, args []string) ([]string, error) {
	if !sshDestination.MatchString(host) || len(args) == 0 || strings.HasPrefix(args[0], "_") || args[0] == "-H" {
		return nil, errors.New("use dock -H [user@]host COMMAND ...")
	}
	action := args
	if len(action) > 2 && (action[0] == "-w" || action[0] == "--workspace") {
		action = action[2:]
	}
	if strings.HasPrefix(action[0], "_") {
		return nil, errors.New("internal commands cannot be forwarded")
	}
	opts := []string{"-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes", "-o", "StrictHostKeyChecking=yes"}
	if path := os.Getenv("DOCK_SSH_CONFIG"); path != "" {
		opts = append(opts, "-F", path)
	}
	if action[0] == "shell" || action[0] == "ssh" && len(action) <= 2 {
		opts = append(opts, "-t")
	} else {
		opts = append(opts, "-T")
	}
	// OpenSSH joins remote arguments with spaces. Send exactly one POSIX
	// command, quoting each literal argument including empty ones.
	command := `export PATH="$HOME/.local/bin:$PATH"; if command -v dock >/dev/null; then bin=dock; else bin="$HOME/dock/dock"; fi; exec "$bin"`
	for _, a := range args {
		command += " '" + strings.ReplaceAll(a, "'", "'\\''") + "'"
	}
	return append(opts, "--", host, command), nil
}

func dispatch(args []string) error {
	if len(args) == 0 || args[0] != "-H" {
		return run(args)
	}
	if len(args) < 3 {
		return errors.New("use dock -H [user@]host COMMAND ...")
	}
	opts, err := remoteArgs(args[1], args[2:])
	if err != nil {
		return err
	}
	cmd := exec.Command("ssh", opts...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
