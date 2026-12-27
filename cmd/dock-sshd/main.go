package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/creack/pty"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type ptyRequest struct {
	Term   string
	Cols   uint32
	Rows   uint32
	Width  uint32
	Height uint32
	Modes  string
}

type directTCPIP struct {
	DestAddr   string
	DestPort   uint32
	OriginAddr string
	OriginPort uint32
}

// Each invocation is one stream from docker exec. No TCP listener.
type stream struct{}

func (stream) Read(b []byte) (int, error)       { return os.Stdin.Read(b) }
func (stream) Write(b []byte) (int, error)      { return os.Stdout.Write(b) }
func (stream) Close() error                     { return os.Stdin.Close() }
func (stream) LocalAddr() net.Addr              { return &net.UnixAddr{Name: "guest", Net: "unix"} }
func (stream) RemoteAddr() net.Addr             { return &net.UnixAddr{Name: "dock", Net: "unix"} }
func (stream) SetDeadline(time.Time) error      { return nil }
func (stream) SetReadDeadline(time.Time) error  { return nil }
func (stream) SetWriteDeadline(time.Time) error { return nil }

func main() {
	if os.Geteuid() == 0 || len(os.Args) != 2 {
		log.Fatal("expected an unprivileged session")
	}
	signer, err := workspaceHostSigner("/tmp")
	if err != nil {
		log.Fatal(err)
	}
	if os.Args[1] == "--public" {
		os.Stdout.Write(ssh.MarshalAuthorizedKey(signer.PublicKey()))
		return
	}
	raw, err := base64.StdEncoding.DecodeString(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	config := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() != "dock" || key.Type() != ssh.KeyAlgoED25519 || !bytes.Equal(raw, key.Marshal()) {
			return nil, errors.New("wrong client key")
		}
		return &ssh.Permissions{}, nil
	}}
	if err := serve(stream{}, config, signer); err != nil {
		log.Fatal(err)
	}
}
func serve(conn net.Conn, config *ssh.ServerConfig, signer ssh.Signer) error {
	config.AddHostKey(signer)
	server, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return err
	}
	defer server.Close()
	go rejectRequests(requests)
	for newChannel := range channels {
		switch newChannel.ChannelType() {
		case "session":
			channel, requests, err := newChannel.Accept()
			if err != nil {
				continue
			}
			go serveSession(channel, requests)
		case "direct-tcpip":
			var request directTCPIP
			if err := ssh.Unmarshal(newChannel.ExtraData(), &request); err != nil || !loopbackTarget(request.DestAddr, request.DestPort) {
				_ = newChannel.Reject(ssh.Prohibited, "forwarding is limited to workspace localhost")
				continue
			}
			channel, requests, err := newChannel.Accept()
			if err != nil {
				continue
			}
			go ssh.DiscardRequests(requests)
			go relayLocal(channel, request.DestPort)
		default:
			_ = newChannel.Reject(ssh.UnknownChannelType, "unsupported channel")
		}
	}
	return nil
}

func rejectRequests(requests <-chan *ssh.Request) {
	for request := range requests {
		_ = request.Reply(false, nil)
	}
}

func loopbackTarget(host string, port uint32) bool {
	if port == 0 || port > 65535 {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func relayLocal(channel ssh.Channel, port uint32) {
	defer channel.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
	if err != nil {
		_, _ = channel.Write([]byte("forward target unavailable\n"))
		return
	}
	defer conn.Close()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(conn, channel); done <- struct{}{} }()
	go func() { _, _ = io.Copy(channel, conn); done <- struct{}{} }()
	<-done
}

func serveSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()
	var cols, rows uint32 = 100, 28
	hasPTY := false
	for request := range requests {
		switch request.Type {
		case "pty-req":
			var req ptyRequest
			if err := ssh.Unmarshal(request.Payload, &req); err != nil || req.Cols < 20 || req.Cols > 400 || req.Rows < 5 || req.Rows > 200 {
				_ = request.Reply(false, nil)
				continue
			}
			cols, rows, hasPTY = req.Cols, req.Rows, true
			_ = request.Reply(true, nil)
		case "window-change":
			if hasPTY {
				var size struct{ Cols, Rows, Width, Height uint32 }
				if ssh.Unmarshal(request.Payload, &size) == nil {
					cols, rows = size.Cols, size.Rows
				}
			}
			_ = request.Reply(hasPTY, nil)
		case "shell", "exec":
			var command string
			if request.Type == "exec" {
				var payload struct{ Command string }
				if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
					_ = request.Reply(false, nil)
					return
				}
				command = payload.Command
			}
			_ = request.Reply(true, nil)
			if hasPTY {
				runPTY(channel, requests, command, cols, rows)
			} else {
				runPipes(channel, command)
			}
			return
		case "subsystem":
			var payload struct{ Name string }
			if err := ssh.Unmarshal(request.Payload, &payload); err != nil || payload.Name != "sftp" {
				_ = request.Reply(false, nil)
				continue
			}
			_ = request.Reply(true, nil)
			runSFTP(channel)
			return
		case "env", "x11-req", "auth-agent-req@openssh.com", "tcpip-forward", "cancel-tcpip-forward":
			_ = request.Reply(false, nil)
		default:
			_ = request.Reply(false, nil)
		}
	}
}

func runSFTP(channel ssh.Channel) {
	server, err := sftp.NewServer(channel, sftp.WithServerWorkingDirectory("/workspace"))
	if err != nil {
		sendExitStatus(channel, err)
		return
	}
	err = server.Serve()
	if err != nil && !errors.Is(err, io.EOF) {
		sendExitStatus(channel, err)
		return
	}
	sendExitStatus(channel, nil)
}

func shellCommand(command string) *exec.Cmd {
	const wrapper = "/usr/local/bin/workspace-shell"
	if _, err := os.Stat(wrapper); err == nil {
		if command != "" {
			return exec.Command(wrapper, "-c", command)
		}
		return exec.Command(wrapper)
	}
	if command != "" {
		return exec.Command("/bin/sh", "-lc", command)
	}
	return exec.Command("/bin/sh", "-l")
}

func runPTY(channel ssh.Channel, requests <-chan *ssh.Request, command string, cols, rows uint32) {
	cmd := shellCommand(command)
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		_, _ = channel.Write([]byte("could not start shell\n"))
		return
	}
	defer file.Close()
	go func() {
		for req := range requests {
			var size struct{ Cols, Rows, Width, Height uint32 }
			ok := req.Type == "window-change" && ssh.Unmarshal(req.Payload, &size) == nil && size.Cols >= 20 && size.Cols <= 400 && size.Rows >= 5 && size.Rows <= 200
			if ok {
				ok = pty.Setsize(file, &pty.Winsize{Cols: uint16(size.Cols), Rows: uint16(size.Rows)}) == nil
			}
			_ = req.Reply(ok, nil)
		}
	}()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(file, channel); _ = file.Close(); done <- struct{}{} }()
	go func() { _, _ = io.Copy(channel, file); done <- struct{}{} }()
	<-done
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	sendExitStatus(channel, err)
}

func runPipes(channel ssh.Channel, command string) {
	cmd := shellCommand(command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = channel, channel, channel.Stderr()
	if err := cmd.Run(); err != nil {
		_, _ = channel.Stderr().Write([]byte("remote command failed\n"))
		sendExitStatus(channel, err)
	} else {
		sendExitStatus(channel, nil)
	}
}

func sendExitStatus(channel ssh.Channel, err error) {
	status := uint32(0)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		status = uint32(exitErr.ExitCode())
	} else if err != nil {
		status = 1
	}
	_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: status}))
}

func workspaceHostSigner(dir string) (ssh.Signer, error) {
	path := filepath.Join(dir, "host_ed25519")
	if signer, err := readWorkspaceHostKey(path); err == nil {
		return signer, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, err
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	tmp, err := os.CreateTemp(dir, ".hostkey-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmpName, path); err != nil {
		if !os.IsExist(err) {
			return nil, err
		}
		return readWorkspaceHostKey(path)
	}
	return ssh.ParsePrivateKey(raw)
}

func readWorkspaceHostKey(path string) (ssh.Signer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		return nil, errors.New("workspace host key permissions are invalid")
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return nil, errors.New("invalid workspace host key")
	}
	return signer, nil
}
