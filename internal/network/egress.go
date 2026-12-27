package network

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"crypto/rand"
)

const egressPort = "443"

var egressAllowedHosts = map[string]struct{}{
	"api.anthropic.com":                    {},
	"api.openai.com":                       {},
	"codeload.github.com":                  {},
	"crates.io":                            {},
	"index.crates.io":                      {},
	"files.pythonhosted.org":               {},
	"generativelanguage.googleapis.com":    {},
	"github.com":                           {},
	"objects.githubusercontent.com":        {},
	"pypi.org":                             {},
	"proxy.golang.org":                     {},
	"raw.githubusercontent.com":            {},
	"registry.npmjs.org":                   {},
	"registry.yarnpkg.com":                 {},
	"release-assets.githubusercontent.com": {},
	"static.crates.io":                     {},
	"storage.googleapis.com":               {},
	"sum.golang.org":                       {},
	// Java, Ruby, containers, runtimes and JS registries beyond npm.
	"repo.maven.apache.org":            {},
	"repo1.maven.org":                  {},
	"plugins.gradle.org":               {},
	"services.gradle.org":              {},
	"rubygems.org":                     {},
	"index.rubygems.org":               {},
	"registry-1.docker.io":             {},
	"auth.docker.io":                   {},
	"production.cloudflare.docker.com": {},
	"nodejs.org":                       {},
	"www.python.org":                   {},
	"jsr.io":                           {},
	"registry.bun.sh":                  {},
}

// Egress policies a workspace owner can choose. Both keep HTTPS-only,
// hostname-only targets and the public-IP check; "open" drops the host list.
const (
	EgressPolicyStandard = "standard"
	EgressPolicyOpen     = "open"
)

// ValidEgressPolicy reports whether policy is one the proxy understands.
func ValidEgressPolicy(policy string) bool {
	return policy == EgressPolicyStandard || policy == EgressPolicyOpen
}

// egressMaxBytes caps one task's proxied traffic (both directions), so a
// runaway agent on the open web can't run up transfer costs or abuse reports.
const egressMaxBytes int64 = 5 << 30

var blockedEgressCIDRs = parseCIDRs([]string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32",
	"2001::/23", "2001:db8::/32", "2002::/16", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
})

type egressLookup func(context.Context, string, string) ([]net.IP, error)
type egressDial func(context.Context, string, string) (net.Conn, error)

// EgressProxy exposes a per-task Unix socket inside one workspace directory.
// It only forwards HTTPS CONNECT requests to an exact hostname allow-list and
// pins each connection to a resolved public IP address.
type EgressProxy struct {
	listener net.Listener
	socket   string
	allowed  map[string]struct{}
	denied   func(string)
	open     atomic.Bool
	ctx      context.Context
	cancel   context.CancelFunc
	lookup   egressLookup
	dial     egressDial

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	slots  chan struct{}
	closed sync.Once

	bytes    atomic.Int64
	maxBytes int64
	hosts    map[string]struct{}
}

// maxRecordedEgressHosts bounds the per-task destination list kept for the log.
const maxRecordedEgressHosts = 200

// Destinations lists the hosts this task connected to (up to 200), sorted.
func (p *EgressProxy) Destinations() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	hosts := make([]string, 0, len(p.hosts))
	for host := range p.hosts {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	return hosts
}

func StartEgressProxy(parent context.Context, workspaceDir string) (*EgressProxy, string, error) {
	return startEgressProxyForHosts(parent, workspaceDir, nil)
}

// StartEgressProxyWithPolicy starts the proxy for a workspace's chosen policy.
// An empty policy means "standard".
func StartEgressProxyWithPolicy(parent context.Context, workspaceDir, policy string) (*EgressProxy, string, error) {
	if policy == "" {
		policy = EgressPolicyStandard
	}
	if !ValidEgressPolicy(policy) {
		return nil, "", fmt.Errorf("unsupported workspace egress policy")
	}
	proxy, socket, err := startEgressProxyForHosts(parent, workspaceDir, nil)
	if err != nil {
		return nil, "", err
	}
	proxy.open.Store(policy == EgressPolicyOpen)
	return proxy, socket, nil
}

// StartRestricted permits only explicit CONNECT hostnames, including an empty set.
func StartRestricted(parent context.Context, workspaceDir string, allowed map[string]struct{}, denied func(string)) (*EgressProxy, string, error) {
	if allowed == nil {
		return nil, "", errors.New("missing allowlist")
	}
	return startEgressProxyForHosts(parent, workspaceDir, allowed, denied)
}
func startEgressProxyForHosts(parent context.Context, workspaceDir string, allowed map[string]struct{}, log ...func(string)) (*EgressProxy, string, error) {
	runID := rand.Text()
	name := ".e-" + strings.ReplaceAll(runID[:12], "-", "") + ".sock"
	socketPath := filepath.Join(workspaceDir, name)
	proxy, err := startEgressProxyWithHosts(parent, socketPath, net.DefaultResolver.LookupIP, (&net.Dialer{Timeout: 10 * time.Second}).DialContext, allowed, log...)
	if err != nil {
		return nil, "", err
	}
	return proxy, filepath.ToSlash(filepath.Join("/workspace", name)), nil
}

func startEgressProxy(parent context.Context, socketPath string, lookup egressLookup, dial egressDial) (*EgressProxy, error) {
	return startEgressProxyWithHosts(parent, socketPath, lookup, dial, nil)
}

func startEgressProxyWithHosts(parent context.Context, socketPath string, lookup egressLookup, dial egressDial, allowed map[string]struct{}, log ...func(string)) (*EgressProxy, error) {
	if socketPath == "" || !filepath.IsAbs(socketPath) || lookup == nil || dial == nil {
		return nil, fmt.Errorf("invalid workspace egress proxy configuration")
	}
	// Linux sockaddr_un.sun_path is 108 bytes including the terminating NUL.
	// Fail before listen so a custom workspace root gets an actionable error.
	if len(socketPath) >= 108 {
		return nil, fmt.Errorf("workspace egress socket path exceeds Linux Unix socket limit")
	}
	if err := os.MkdirAll(filepath.Dir(socketPath), 0700); err != nil {
		return nil, fmt.Errorf("prepare workspace egress socket directory: %w", err)
	}
	if _, err := os.Lstat(socketPath); err == nil {
		return nil, fmt.Errorf("workspace egress socket path already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect workspace egress socket path: %w", err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("listen on workspace egress socket: %w", err)
	}
	root, err := os.OpenRoot(filepath.Dir(socketPath))
	if err != nil {
		listener.Close()
		return nil, err
	}
	defer root.Close()
	if err := root.Chmod(filepath.Base(socketPath), 0600); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		return nil, fmt.Errorf("protect workspace egress socket: %w", err)
	}
	if unixListener, ok := listener.(*net.UnixListener); ok {
		unixListener.SetUnlinkOnClose(true)
	}
	ctx, cancel := context.WithCancel(parent)
	if allowed == nil {
		allowed = egressAllowedHosts
	}
	proxy := &EgressProxy{listener: listener, socket: socketPath, allowed: allowed, ctx: ctx, cancel: cancel, lookup: lookup, dial: dial, conns: make(map[net.Conn]struct{}), slots: make(chan struct{}, 16), maxBytes: egressMaxBytes, hosts: make(map[string]struct{})}
	if len(log) > 0 {
		proxy.denied = log[0]
	}
	go proxy.serve()
	return proxy, nil
}

func (p *EgressProxy) Close() error {
	var closeErr error
	p.closed.Do(func() {
		p.cancel()
		closeErr = p.listener.Close()
		p.mu.Lock()
		for conn := range p.conns {
			_ = conn.Close()
		}
		p.mu.Unlock()
		_ = os.Remove(p.socket)
	})
	if errors.Is(closeErr, net.ErrClosed) {
		return nil
	}
	return closeErr
}

func (p *EgressProxy) Probe() error {
	conn, err := net.DialTimeout("unix", p.socket, 2*time.Second)
	if err != nil {
		return fmt.Errorf("connect to workspace egress socket: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(conn, "example.invalid:443\n"); err != nil {
		return fmt.Errorf("send workspace egress probe: %w", err)
	}
	response, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(response) != "DENIED" {
		return fmt.Errorf("workspace egress probe was not denied")
	}
	return nil
}

func (p *EgressProxy) serve() {
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			return
		}
		select {
		case p.slots <- struct{}{}:
		default:
			_, _ = io.WriteString(conn, "DENIED\n")
			_ = conn.Close()
			continue
		}
		p.track(conn, true)
		go func() {
			defer func() { <-p.slots }()
			p.handle(conn)
		}()
	}
}

func (p *EgressProxy) handle(client net.Conn) {
	defer func() {
		p.track(client, false)
		_ = client.Close()
	}()
	_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
	reader := bufio.NewReaderSize(client, 512)
	line, err := reader.ReadSlice('\n')
	deny := func() {
		if p.denied != nil {
			p.denied(strings.TrimSpace(string(line)))
		}
		_, _ = io.WriteString(client, "DENIED\n")
	}
	if err != nil || len(line) > 255 {
		deny()
		return
	}
	host, port, err := p.validate(strings.TrimSpace(string(line)))
	if err != nil || p.bytes.Load() >= p.maxBytes {
		deny()
		return
	}
	ipCtx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	ips, err := p.lookup(ipCtx, "ip", host)
	cancel()
	if err != nil || len(ips) == 0 {
		deny()
		return
	}
	for _, ip := range ips {
		if !publicEgressIP(ip) {
			deny()
			return
		}
	}
	var upstream net.Conn
	for _, ip := range ips {
		connectCtx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		upstream, err = p.dial(connectCtx, "tcp", net.JoinHostPort(ip.String(), port))
		cancel()
		if err == nil {
			break
		}
	}
	if err != nil || upstream == nil {
		deny()
		return
	}
	p.mu.Lock()
	if len(p.hosts) < maxRecordedEgressHosts {
		p.hosts[host] = struct{}{}
	}
	p.mu.Unlock()
	p.track(upstream, true)
	defer func() {
		p.track(upstream, false)
		_ = upstream.Close()
	}()
	_ = client.SetReadDeadline(time.Time{})
	if _, err := io.WriteString(client, "OK\n"); err != nil {
		return
	}
	finished := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, p.counted(reader))
		if half, ok := upstream.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
		finished <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, p.counted(upstream))
		if half, ok := client.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
		finished <- struct{}{}
	}()
	<-finished
}

// counted wraps a reader so its bytes add to the task total, and stops reading
// once the total passes the cap (ending that tunnel).
func (p *EgressProxy) counted(r io.Reader) io.Reader {
	return readerFunc(func(b []byte) (int, error) {
		if p.bytes.Load() >= p.maxBytes {
			return 0, io.EOF
		}
		n, err := r.Read(b)
		p.bytes.Add(int64(n))
		return n, err
	})
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func (p *EgressProxy) track(conn net.Conn, add bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if add {
		p.conns[conn] = struct{}{}
	} else {
		delete(p.conns, conn)
	}
}

// validate applies the proxy's policy: the exact host list, or in open mode any
// well-formed public hostname. Port and IP-literal rules are the same for both.
func (p *EgressProxy) validate(target string) (string, string, error) {
	if !p.open.Load() {
		return validateEgressTargetFrom(target, p.allowed)
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || port != egressPort || host == "" || len(host) > 253 || net.ParseIP(host) != nil ||
		strings.HasSuffix(host, ".") || !strings.Contains(host, ".") || strings.ContainsAny(host, "/\\@ ") {
		return "", "", fmt.Errorf("unsupported egress destination")
	}
	return strings.ToLower(host), port, nil
}

// BytesUsed reports this task's proxied traffic in both directions.
func (p *EgressProxy) BytesUsed() int64 { return p.bytes.Load() }

func validateEgressTarget(target string) (string, string, error) {
	return validateEgressTargetFrom(target, egressAllowedHosts)
}

func validateEgressTargetFrom(target string, allowed map[string]struct{}) (string, string, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil || port != egressPort || host == "" || net.ParseIP(host) != nil || strings.HasSuffix(host, ".") {
		return "", "", fmt.Errorf("unsupported egress destination")
	}
	host = strings.ToLower(host)
	if _, ok := allowed[host]; !ok {
		return "", "", fmt.Errorf("egress destination is not allowed")
	}
	return host, port, nil
}

func publicEgressIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, network := range blockedEgressCIDRs {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

func parseCIDRs(values []string) []*net.IPNet {
	networks := make([]*net.IPNet, 0, len(values))
	for _, value := range values {
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			panic("invalid built-in egress CIDR: " + value)
		}
		networks = append(networks, network)
	}
	return networks
}
