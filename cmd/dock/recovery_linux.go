package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const serviceName = "memrohq-dock-agent.service"
const unit = `[Unit]
Description=Restore the local Dock agent
StartLimitIntervalSec=0

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=%h/.local/share/dock/recover _recover
Restart=on-failure
RestartSec=30
TimeoutStartSec=120

[Install]
WantedBy=default.target
`

// The watch runs every minute after startup: it brings back a workspace or agent
// session that stopped, unless the person stopped it or the agent needs attention.
const watchUnit = `[Unit]
Description=Keep the local Dock agent running

[Service]
Type=oneshot
ExecStart=%h/.local/share/dock/recover _watch
TimeoutStartSec=120
`
const watchTimer = `[Unit]
Description=Check the local Dock agent every minute

[Timer]
OnBootSec=2min
OnUnitInactiveSec=1min

[Install]
WantedBy=timers.target
`

// agentStatus is what the guest's workspace-supervise last wrote.
type agentStatus struct {
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	Exit    *int   `json:"exit"`
	At      string `json:"at"`
}

func statusPath(dir string) string { return filepath.Join(dir, ".dock-agent-status") }

func readStatus(dir string) (agentStatus, bool) {
	var s agentStatus
	data, err := os.ReadFile(statusPath(dir))
	if err != nil || json.Unmarshal(data, &s) != nil || s.State == "" {
		return s, false
	}
	return s, true
}

// describe is the agent column of dock list and the agent line of dock status.
func (s agentStatus) describe() string {
	switch {
	case s.State == "restarting" && s.Exit != nil:
		return fmt.Sprintf("restarting (attempt %d, exit %d)", s.Attempt+1, *s.Exit)
	case s.State == "needs-attention" && s.Exit != nil:
		return fmt.Sprintf("needs attention (exit %d); dock up restarts it", *s.Exit)
	case s.State == "exited" || s.State == "stopped":
		if s.Exit != nil {
			return fmt.Sprintf("%s (exit %d)", s.State, *s.Exit)
		}
	}
	return s.State
}

// stoppedMarker records a dock stop, so the watch leaves that workspace alone.
func stoppedMarker(root string) string { return filepath.Join(root, "stopped-by-user") }

// Keep configuration and the recovery executable outside the guest bind mount.
func replaceFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".install-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func readAgent(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, "agent.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var argv []string
	if json.Unmarshal(data, &argv) != nil || len(argv) == 0 || argv[0] == "" {
		return nil, errors.New("invalid agent.json")
	}
	return argv, nil
}

func configure(root, key string, args []string) error {
	service, body := serviceName, unit
	if key != defaultName {
		if !validName.MatchString(key) {
			return errors.New("invalid workspace name")
		}
		service = "memrohq-dock-agent-" + key + ".service"
		body = strings.Replace(unit, "dock/recover _recover", "dock/w/"+key+"/recover -w "+key+" _recover", 1)
	}
	service, body = recoveryRuntime(service, body)
	config := filepath.Join(root, "agent.json")
	if len(args) == 1 && args[0] == "disable" {
		if err := os.Remove(config); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// Leave the live workspace and its proxy alone.
		watch := watchName(service)
		_ = terminal("systemctl", "--user", "disable", "--now", watch+".timer")
		_ = terminal("systemctl", "--user", "disable", watch+".service")
		return terminal("systemctl", "--user", "disable", service)
	}
	if len(args) < 2 || args[0] != "enable" || args[1] == "" {
		return errors.New(usage)
	}
	data, err := json.Marshal(args[1:])
	if err != nil {
		return err
	}
	old, err := os.ReadFile(config)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if old != nil && string(old) != string(data) {
		return errors.New("disable the previous agent and end its tmux session first")
	}
	bin, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return err
	}
	if err = replaceFile(filepath.Join(root, "recover"), bin, 0700); err != nil {
		return err
	}
	path := filepath.Join(root, service)
	if err = replaceFile(path, []byte(body), 0600); err != nil {
		return err
	}
	if err = terminal("systemctl", "--user", "enable", path); err != nil {
		return err
	}
	watch := watchName(service)
	// The same recovery command as the startup unit, with _watch for _recover.
	execLine := strings.SplitN(strings.SplitN(body, "ExecStart=", 2)[1], "\n", 2)[0]
	watchBody := strings.Replace(watchUnit, "%h/.local/share/dock/recover _watch", strings.Replace(execLine, " _recover", " _watch", 1), 1)
	if env := envLines(body); env != "" {
		watchBody = strings.Replace(watchBody, "[Service]\n", "[Service]\n"+env, 1)
	}
	if err = replaceFile(filepath.Join(root, watch+".service"), []byte(watchBody), 0600); err != nil {
		return err
	}
	if err = replaceFile(filepath.Join(root, watch+".timer"), []byte(watchTimer), 0600); err != nil {
		return err
	}
	if err = terminal("systemctl", "--user", "link", filepath.Join(root, watch+".service")); err != nil {
		return err
	}
	if err = terminal("systemctl", "--user", "enable", "--now", filepath.Join(root, watch+".timer")); err != nil {
		return err
	}
	if err = replaceFile(config, data, 0600); err != nil {
		return err
	}
	fmt.Printf("Recovery enabled. Run dock up %s to launch the agent now.\n", key)
	return nil
}

func launch(id string, argv []string) error {
	if !idPattern.MatchString(id) || len(argv) == 0 {
		return errors.New("invalid agent launch")
	}
	// tmux receives multiple argv elements and runs the supervisor directly.
	// No agent arguments are evaluated by a host shell or systemd.
	check := guestExec(id, false, "tmux", "has-session", "-t", "=dock-agent")
	cmd := exec.Command(check[0], check[1:]...)
	if cmd.Run() == nil {
		return nil
	}
	args := []string{"workspace-shell", "-c", `exec tmux new-session -d -s dock-agent /usr/local/bin/workspace-supervise "$@"`, "dock"}
	return guestRun(id, false, append(args, argv...)...)
}

// watchName is the watch units' name for a recovery service: "memrohq-dock-agent-watch".
func watchName(service string) string { return strings.TrimSuffix(service, ".service") + "-watch" }

// envLines are the recovery unit's Environment= lines (the containerd backend's), for the watch.
func envLines(body string) string {
	var out strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "Environment=") {
			out.WriteString(line + "\n")
		}
	}
	return out.String()
}
