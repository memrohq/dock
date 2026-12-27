// The guest can reach the internet only through the host's CONNECT proxy.
package main

import (
	"bufio"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

func main() {
	p, _, err := listenGuestProxy("/workspace/.e-workspace.sock", "127.0.0.1:17891")
	if err != nil {
		log.Fatal(err)
	}
	defer p.Close()
	select {}
}

type guestEgressProxy struct {
	server     *http.Server
	listener   net.Listener
	socketPath string
	mu         sync.Mutex
	conns      map[net.Conn]struct{}
	slots      chan struct{}
	closed     sync.Once
}

func listenGuestProxy(socketPath, address string) (*guestEgressProxy, string, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, "", err
	}
	proxy := &guestEgressProxy{listener: listener, socketPath: socketPath, conns: make(map[net.Conn]struct{}), slots: make(chan struct{}, 16)}
	proxy.server = &http.Server{Handler: http.HandlerFunc(proxy.handle)}
	go func() { _ = proxy.server.Serve(listener) }()
	return proxy, "http://" + listener.Addr().String(), nil
}

func (p *guestEgressProxy) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "HTTPS CONNECT only", http.StatusMethodNotAllowed)
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || host == "" || port != "443" || net.ParseIP(host) != nil {
		http.Error(w, "Destination denied", http.StatusForbidden)
		return
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		http.Error(w, "Egress capacity reached", http.StatusServiceUnavailable)
		return
	}
	upstream, err := net.DialTimeout("unix", p.socketPath, 5*time.Second)
	if err != nil {
		http.Error(w, "Egress unavailable", http.StatusBadGateway)
		return
	}
	p.track(upstream, true)
	defer func() {
		p.track(upstream, false)
		_ = upstream.Close()
	}()
	_ = upstream.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(upstream, net.JoinHostPort(host, port)+"\n"); err != nil {
		http.Error(w, "Egress unavailable", http.StatusBadGateway)
		return
	}
	upstreamReader := bufio.NewReader(upstream)
	status, err := upstreamReader.ReadString('\n')
	if err != nil || strings.TrimSpace(status) != "OK" {
		http.Error(w, "Destination denied", http.StatusForbidden)
		return
	}
	_ = upstream.SetDeadline(time.Time{})
	client, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	p.track(client, true)
	defer func() {
		p.track(client, false)
		_ = client.Close()
	}()
	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if err := rw.Flush(); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, rw.Reader)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstreamReader)
		done <- struct{}{}
	}()
	<-done
}

func (p *guestEgressProxy) track(conn net.Conn, add bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if add {
		p.conns[conn] = struct{}{}
	} else {
		delete(p.conns, conn)
	}
}

func (p *guestEgressProxy) Close() error {
	var err error
	p.closed.Do(func() {
		err = p.server.Close()
		p.mu.Lock()
		for conn := range p.conns {
			_ = conn.Close()
		}
		p.mu.Unlock()
	})
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
