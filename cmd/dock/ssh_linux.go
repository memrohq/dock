package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Obtain the host key from the selected local container and pin it for this
// connection. Only a fresh public client key crosses into the guest.
func connectSSH(id string, args []string) error {
	if !idPattern.MatchString(id) {
		return errors.New("invalid container ID")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		return err
	}
	block, err := ssh.MarshalPrivateKey(priv, "dock")
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "dock-ssh-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	identity, known := filepath.Join(temp, "identity"), filepath.Join(temp, "known_hosts")
	if err = os.WriteFile(identity, pem.EncodeToMemory(block), 0600); err != nil {
		return err
	}
	get := guestExec(id, false, "/usr/local/bin/dock-sshd", "--public")
	guest, err := output(get[0], get[1:]...)
	if err != nil {
		return err
	}
	host, _, _, _, err := ssh.ParseAuthorizedKey([]byte(guest))
	if err != nil || host.Type() != ssh.KeyAlgoED25519 {
		return errors.New("invalid guest key")
	}
	if err = os.WriteFile(known, append([]byte("dock.local "), ssh.MarshalAuthorizedKey(host)...), 0600); err != nil {
		return err
	}
	proxy := "ProxyCommand=" + strings.Join(guestExec(id, false, "/usr/local/bin/dock-sshd", base64.StdEncoding.EncodeToString(key.Marshal())), " ")
	opts := []string{"-F", "/dev/null", "-i", identity, "-o", "IdentityAgent=none", "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + known, "-o", proxy, "--", "dock@dock.local"}
	// "dock ssh -- COMMAND": the -- ends Dock's options and isn't part of the command.
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) > 0 {
		opts = append(opts, strings.Join(args, " "))
	}
	return terminal("ssh", opts...)
}
