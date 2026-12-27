package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

type coordinator struct {
	Enabled bool
	Port    int
	Token   string
	Machine string `json:"machine_id"`
	// Mac is set when the coordinator runs on the Mac outside Dock's Lima VM.
	Mac bool `json:"-"`
}

// macHost is how a Lima VM reaches the Mac's loopback. The address is fixed
// here, never read from a file, so a changed file can't redirect the token.
const macHost = "host.lima.internal"

func localBoard() (coordinator, bool) {
	var c coordinator
	home := os.Getenv("MEMRO_HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" || os.Getenv("DOCK_MEMRO") == "off" {
		return c, false
	}
	valid := func() bool { return c.Enabled && c.Port > 0 && c.Port <= 65535 && c.Token != "" && c.Machine != "" }
	if b, err := os.ReadFile(filepath.Join(home, ".memro", "local.json")); err == nil && json.Unmarshal(b, &c) == nil && valid() {
		return c, true
	}
	// Written by setup-macos.sh from the Mac's own coordinator settings.
	// shortcut: a rotated coordinator token needs setup-macos.sh again, upgrade if tokens start rotating.
	c = coordinator{}
	if b, err := os.ReadFile(filepath.Join(home, ".memro", "dock-mac.json")); err == nil && json.Unmarshal(b, &c) == nil && valid() {
		c.Mac = true
		return c, true
	}
	return coordinator{}, false
}

// Keep authentication and updates on one loopback connection. Never follow
// redirects, inherit proxy settings or send a token before verifying proof.
func (c coordinator) report(session, name, state string, since time.Time) bool {
	mapped := map[string]string{"running": "working", "restarting": "working", "needs-attention": "waiting_for_you", "stopped": "stopped", "exited": "finished"}[state]
	if mapped == "" {
		return false
	}
	address := fmt.Sprintf("127.0.0.1:%d", c.Port)
	if c.Mac {
		address = fmt.Sprintf("%s:%d", macHost, c.Port)
	}
	conn, err := net.DialTimeout("tcp", address, 200*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	reader := bufio.NewReader(conn)
	call := func(path string, body any, reply any) bool {
		method := "GET"
		var payload []byte
		if body != nil {
			method = "POST"
			payload, _ = json.Marshal(body)
		}
		req, err := http.NewRequest(method, "http://"+address+path, bytes.NewReader(payload))
		if err != nil {
			return false
		}
		if body != nil {
			req.Header.Set("Authorization", "Bearer "+c.Token)
			req.Header.Set("Content-Type", "application/json")
		}
		if req.Write(conn) != nil {
			return false
		}
		res, err := http.ReadResponse(reader, req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 8193))
		return err == nil && len(data) <= 8192 && res.StatusCode == 200 && (reply == nil || json.Unmarshal(data, reply) == nil)
	}
	nonce := rand.Text()
	var health struct {
		Proof   string
		Machine string `json:"machine_id"`
	}
	if !call("/health?nonce="+nonce, nil, &health) || health.Machine != c.Machine {
		return false
	}
	mac := hmac.New(sha256.New, []byte(c.Token))
	mac.Write([]byte(nonce))
	if !hmac.Equal([]byte(health.Proof), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		return false
	}
	status := map[string]any{"v": 1, "state": mapped, "machine": c.Machine, "platform": "linux", "tool": "dock", "state_since": since.UTC().Format(time.RFC3339Nano), "event_at_ms": time.Now().UnixMilli(), "dock_state": state, "summary": name + " · " + state}
	if state == "needs-attention" {
		status["waiting_reason"] = "question"
	}
	claim := map[string]any{"session_id": session, "resource": "agents/" + session, "intent": "Dock · " + name + " · " + state, "status": status, "ttl_seconds": 90}
	var answer struct {
		Granted bool
		Ignored bool
	}
	if !call("/coordination/claim", claim, &answer) || !answer.Granted || answer.Ignored {
		return false
	}
	if mapped == "stopped" || mapped == "finished" {
		return call("/coordination/release", map[string]string{"resource": "agents/" + session, "session_id": session}, nil)
	}
	return true
}

// The guest controls this file. Accept only a short, regular status record
// and never send free-form guest data, command arguments or paths.
func boardState(dir string) string {
	f, err := os.OpenFile(statusPath(dir), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return ""
	}
	var s agentStatus
	if json.NewDecoder(io.LimitReader(f, 1024)).Decode(&s) != nil {
		return ""
	}
	switch s.State {
	case "running", "restarting", "needs-attention", "stopped", "exited":
		return s.State
	}
	return ""
}

// One observer per proxy lifetime. Coalesce unchanged samples and expire
// orphaned leases even if the coordinator or the host disappears.
func (w workspace) observeBoard(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var previous string
	var since, sent time.Time
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
		}
		ending := ctx.Err() != nil
		c, enabled := localBoard()
		if enabled {
			_, err := os.Stat(filepath.Join(filepath.Dir(w.dir), "agent.json"))
			state := ""
			if err == nil {
				state = boardState(w.data())
			}
			if ending || os.IsNotExist(err) {
				if previous != "" && previous != "exited" {
					state = "stopped"
				} else {
					state = ""
				}
			}
			if state != "" {
				if state != previous {
					since = time.Now()
					sent = time.Time{}
					previous = state
				}
				terminal := state == "stopped" || state == "exited"
				if sent.IsZero() || !terminal && time.Since(sent) >= 30*time.Second {
					session := "dock:" + w.name + "@" + c.Machine
					if native() {
						session = "ctr-" + session
					}
					if c.report(session, w.key, state, since) {
						sent = time.Now()
					}
				}
			}
		}
		if ending {
			return
		}
	}
}
