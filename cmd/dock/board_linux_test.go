package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoardLifecycle(t *testing.T) {
	for state, mapped := range map[string]string{"running": "working", "restarting": "working", "needs-attention": "waiting_for_you", "exited": "finished", "stopped": "stopped"} {
		t.Run(state, func(t *testing.T) {
			var claims, releases atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					if r.Header.Get("Authorization") != "" {
						t.Error("premature token")
					}
					mac := hmac.New(sha256.New, []byte("local"))
					mac.Write([]byte(r.URL.Query().Get("nonce")))
					json.NewEncoder(w).Encode(map[string]string{"machine_id": "abc", "proof": hex.EncodeToString(mac.Sum(nil))})
					return
				}
				if r.Header.Get("Authorization") != "Bearer local" {
					t.Error("missing auth")
				}
				if r.URL.Path == "/coordination/release" {
					releases.Add(1)
					return
				}
				var msg struct {
					Resource string
					Status   map[string]any
				}
				if json.NewDecoder(r.Body).Decode(&msg) != nil || msg.Resource != "agents/dock:test" || msg.Status["machine"] != "abc" || msg.Status["state"] != mapped || msg.Status["dock_state"] != state {
					t.Error(msg)
				}
				claims.Add(1)
				w.Write([]byte(`{"granted":true}`))
			}))
			defer srv.Close()
			c := coordinator{Enabled: true, Port: srv.Listener.Addr().(*net.TCPAddr).Port, Token: "local", Machine: "abc"}
			if !c.report("dock:test", "test", state, time.Now()) || claims.Load() != 1 || (releases.Load() == 1) != (mapped == "stopped" || mapped == "finished") {
				t.Fatal("wrong lifecycle")
			}
		})
	}
}
func TestBoardOptional(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MEMRO_HOME", home)
	if _, ok := localBoard(); ok {
		t.Fatal("no coordinator")
	}
	if err := os.Symlink("/dev/zero", statusPath(home)); err != nil {
		t.Fatal(err)
	}
	if boardState(home) != "" {
		t.Fatal("followed symlink")
	}
	if err := os.Mkdir(filepath.Join(home, ".memro"), 0700); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("leaked token")
		}
		w.Write([]byte(`{"proof":"invalid","machine_id":"abc"}`))
	}))
	defer srv.Close()
	c := coordinator{Enabled: true, Port: srv.Listener.Addr().(*net.TCPAddr).Port, Token: "local", Machine: "abc"}
	b, _ := json.Marshal(c)
	if err := os.WriteFile(filepath.Join(home, ".memro/local.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := localBoard(); !ok || got != c {
		t.Fatal(got)
	}
	if c.report("dock:test", "test", "running", time.Now()) {
		t.Fatal("trusted wrong process")
	}
	t.Setenv("DOCK_MEMRO", "off")
	if _, ok := localBoard(); ok {
		t.Fatal("opt out ignored")
	}
}

func TestBoardFromMac(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MEMRO_HOME", home)
	t.Setenv("DOCK_MEMRO", "")
	if err := os.Mkdir(filepath.Join(home, ".memro"), 0700); err != nil {
		t.Fatal(err)
	}
	// A host field in the file is ignored: the Mac address is fixed in code.
	body := `{"enabled":true,"port":47817,"token":"t","machine_id":"m","host":"evil.example"}`
	if err := os.WriteFile(filepath.Join(home, ".memro/dock-mac.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	c, ok := localBoard()
	if !ok || !c.Mac || c.Port != 47817 {
		t.Fatal(c, ok)
	}
	// A coordinator inside the VM wins over the Mac's.
	local := `{"enabled":true,"port":1234,"token":"t","machine_id":"m"}`
	if err := os.WriteFile(filepath.Join(home, ".memro/local.json"), []byte(local), 0600); err != nil {
		t.Fatal(err)
	}
	if c, ok = localBoard(); !ok || c.Mac || c.Port != 1234 {
		t.Fatal(c, ok)
	}
}
