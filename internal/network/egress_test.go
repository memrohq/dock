package network

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestValidateEgressTargetUsesExactHTTPSAllowlist(t *testing.T) {
	for _, target := range []string{"api.openai.com:443", "api.anthropic.com:443", "github.com:443", "registry.npmjs.org:443"} {
		host, port, err := validateEgressTarget(target)
		if err != nil || port != "443" || host == "" {
			t.Errorf("validateEgressTarget(%q) = (%q, %q, %v)", target, host, port, err)
		}
	}
	for _, target := range []string{"example.com:443", "api.openai.com.evil:443", "127.0.0.1:443", "api.openai.com:80", "api.openai.com.:443"} {
		if _, _, err := validateEgressTarget(target); err == nil {
			t.Errorf("validateEgressTarget(%q) accepted a disallowed destination", target)
		}
	}
}

func TestPublicEgressIPBlocksPrivateAndMetadataRanges(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.1.2.3", "100.64.0.1", "169.254.169.254", "172.16.0.1", "192.168.1.1", "::1", "fc00::1", "fe80::1", "fec0::1", "2001:db8::1", "64:ff9b::a00:1", "::ffff:169.254.169.254"} {
		if publicEgressIP(net.ParseIP(raw)) {
			t.Errorf("publicEgressIP(%s) = true, want blocked", raw)
		}
	}
	if !publicEgressIP(net.ParseIP("93.184.216.34")) {
		t.Fatal("publicEgressIP rejected a public address")
	}
}

func TestEgressProxyDeniesUnknownHostnameWithoutResolvingIt(t *testing.T) {
	proxy, path := newTestEgressProxy(t, func(context.Context, string, string) ([]net.IP, error) {
		t.Fatal("disallowed hostname was resolved")
		return nil, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("disallowed hostname was dialed")
		return nil, nil
	})
	_ = proxy
	conn := dialTestEgress(t, path)
	_, _ = io.WriteString(conn, "example.com:443\n")
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	response, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	if string(response) != "DENIED\n" {
		t.Fatalf("proxy response = %q, want DENIED", response)
	}
}

func TestEgressProxyProbeVerifiesListenerAndPolicy(t *testing.T) {
	proxy, _ := newTestEgressProxy(t, func(context.Context, string, string) ([]net.IP, error) {
		t.Fatal("probe must not resolve a destination")
		return nil, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("probe must not dial a destination")
		return nil, nil
	})
	for range 3 {
		if err := proxy.Probe(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEgressProxyRejectsPrivateDNSAnswers(t *testing.T) {
	dialed := false
	proxy, path := newTestEgressProxy(t, func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		dialed = true
		return nil, nil
	})
	_ = proxy
	conn := dialTestEgress(t, path)
	_, _ = io.WriteString(conn, "api.openai.com:443\n")
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	response, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	if string(response) != "DENIED\n" || dialed {
		t.Fatalf("proxy response=%q dialed=%v; private DNS answer must be denied before dialing", response, dialed)
	}
}

func TestEgressProxyTunnelsAllowlistedPublicDestination(t *testing.T) {
	proxy, path := newTestEgressProxy(t, func(_ context.Context, network, host string) ([]net.IP, error) {
		if network != "ip" || host != "api.openai.com" {
			t.Fatalf("lookup(%q, %q)", network, host)
		}
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}, func(_ context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != "93.184.216.34:443" {
			t.Fatalf("dial(%q, %q)", network, address)
		}
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			buffer := make([]byte, 4)
			_, _ = io.ReadFull(server, buffer)
			_, _ = server.Write([]byte("pong"))
		}()
		return client, nil
	})
	_ = proxy
	conn := dialTestEgress(t, path)
	_, _ = io.WriteString(conn, "api.openai.com:443\n")
	reader := make([]byte, 3)
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := io.ReadFull(conn, reader); err != nil || string(reader) != "OK\n" {
		t.Fatalf("tunnel handshake = %q, %v", reader, err)
	}
	_, _ = conn.Write([]byte("ping"))
	response := make([]byte, 4)
	if _, err := io.ReadFull(conn, response); err != nil || string(response) != "pong" {
		t.Fatalf("tunnel response = %q, %v", response, err)
	}
	_ = conn.Close()
}

func newTestEgressProxy(t *testing.T, lookup egressLookup, dial egressDial) (*EgressProxy, string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("workspace egress proxy uses Linux Unix-domain sockets")
	}
	dir, err := os.MkdirTemp("", "dock-egress-test-")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "proxy.sock")
	proxy, err := startEgressProxy(context.Background(), path, lookup, dial)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = proxy.Close()
		_ = os.RemoveAll(dir)
	})
	return proxy, path
}

func dialTestEgress(t *testing.T, path string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestEgressSocketPathIsShortEnoughForLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux Unix-domain socket path limit")
	}
	proxy, guestPath, err := StartEgressProxy(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	if len(guestPath) > 108 || !strings.HasPrefix(guestPath, "/workspace/.e-") {
		t.Fatalf("guest socket path = %q", guestPath)
	}
}

func TestStartEgressProxyRejectsLongSocketPath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux Unix-domain socket path limit")
	}
	path := filepath.Join(string(filepath.Separator), strings.Repeat("a", 105), "proxy.sock")
	if _, err := startEgressProxy(context.Background(), path, net.DefaultResolver.LookupIP, (&net.Dialer{}).DialContext); err == nil || !strings.Contains(err.Error(), "socket path exceeds") {
		t.Fatalf("startEgressProxy(long path) error = %v", err)
	}
}

func TestStandardEgressAllowsCommonPackageSources(t *testing.T) {
	standard := &EgressProxy{allowed: egressAllowedHosts}
	for _, target := range []string{"index.crates.io:443", "rubygems.org:443", "repo1.maven.org:443", "registry-1.docker.io:443", "nodejs.org:443", "jsr.io:443"} {
		if _, _, err := standard.validate(target); err != nil {
			t.Errorf("standard policy must allow %s: %v", target, err)
		}
	}
	if _, _, err := standard.validate("docs.python.org:443"); err == nil {
		t.Error("standard policy must still block hosts outside the list")
	}
}

func TestOpenEgressAllowsAnyPublicHostnameButKeepsTheRules(t *testing.T) {
	open := &EgressProxy{}
	open.open.Store(true)
	for _, target := range []string{"docs.python.org:443", "example.com:443", "Stack.Overflow.com:443"} {
		if host, port, err := open.validate(target); err != nil || port != "443" || host != strings.ToLower(strings.TrimSuffix(target, ":443")) {
			t.Errorf("open policy validate(%q) = (%q, %q, %v)", target, host, port, err)
		}
	}
	// Same rules as standard: HTTPS port only, hostnames only, no trailing dot or odd characters.
	for _, target := range []string{"example.com:80", "example.com:25", "93.184.216.34:443", "[::1]:443", "localhost:443", "example.com.:443", "a b.com:443", "user@example.com:443", ":443"} {
		if _, _, err := open.validate(target); err == nil {
			t.Errorf("open policy accepted %q", target)
		}
	}
}

func TestStartEgressProxyWithPolicyRejectsUnknownPolicy(t *testing.T) {
	if _, _, err := StartEgressProxyWithPolicy(context.Background(), t.TempDir(), "everything"); err == nil {
		t.Fatal("unknown egress policy was accepted")
	}
	for _, policy := range []string{"standard", "open"} {
		if !ValidEgressPolicy(policy) {
			t.Errorf("ValidEgressPolicy(%q) = false", policy)
		}
	}
}

func TestOpenEgressStillRejectsPrivateDNSAnswers(t *testing.T) {
	dialed := false
	proxy, path := newTestEgressProxy(t, func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("169.254.169.254")}, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		dialed = true
		return nil, nil
	})
	proxy.open.Store(true)
	conn := dialTestEgress(t, path)
	_, _ = io.WriteString(conn, "metadata.example.com:443\n")
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	response, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	if string(response) != "DENIED\n" || dialed {
		t.Fatalf("open policy response=%q dialed=%v; a hostname resolving to metadata must be denied", response, dialed)
	}
}

func TestEgressProxyDeniesNewConnectionsOnceTheByteCapIsUsed(t *testing.T) {
	dialed := false
	proxy, path := newTestEgressProxy(t, func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		dialed = true
		client, server := net.Pipe()
		go server.Close()
		return client, nil
	})
	proxy.bytes.Store(proxy.maxBytes)
	conn := dialTestEgress(t, path)
	_, _ = io.WriteString(conn, "api.openai.com:443\n")
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	response, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	if string(response) != "DENIED\n" || dialed {
		t.Fatalf("over-cap response=%q dialed=%v; a task past its byte cap must not open new tunnels", response, dialed)
	}
}

func TestCountedReaderAddsBytesAndStopsAtTheCap(t *testing.T) {
	proxy := &EgressProxy{maxBytes: 10}
	n, err := io.Copy(io.Discard, proxy.counted(strings.NewReader("0123456789abcdef")))
	if err != nil || proxy.BytesUsed() < 10 || n > 16 {
		t.Fatalf("copied %d bytes, used %d, err %v", n, proxy.BytesUsed(), err)
	}
	if more, _ := proxy.counted(strings.NewReader("x")).Read(make([]byte, 1)); more != 0 {
		t.Fatal("a reader past the cap must not read more")
	}
}

func TestEgressProxyRecordsTheHostsATaskReached(t *testing.T) {
	proxy, path := newTestEgressProxy(t, func(context.Context, string, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			_, _ = server.Write([]byte("hi"))
		}()
		return client, nil
	})
	proxy.open.Store(true)
	conn := dialTestEgress(t, path)
	_, _ = io.WriteString(conn, "Docs.Example.com:443\n")
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	_, _ = io.ReadAll(conn)
	if got := proxy.Destinations(); len(got) != 1 || got[0] != "docs.example.com" {
		t.Fatalf("Destinations() = %v", got)
	}
	if proxy.BytesUsed() == 0 {
		t.Fatal("BytesUsed() did not count the tunnelled bytes")
	}
}
