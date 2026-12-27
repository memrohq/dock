package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/memrohq/dock/internal/network"
)

var domainLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func domains(value string) (map[string]struct{}, error) {
	allowed := make(map[string]struct{})
	if value == "none" {
		return allowed, nil
	}
	if value == "open" {
		return nil, nil
	}
	for _, host := range strings.Split(strings.ToLower(value), ",") {
		bad := errors.New("use exact comma-separated DNS names, open or none")
		if len(host) > 251 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
			return nil, bad
		}
		for _, part := range strings.Split(host, ".") {
			if !domainLabel.MatchString(part) {
				return nil, bad
			}
		}
		allowed[host] = struct{}{}
	}
	return allowed, nil
}

func (w workspace) startProxy(ctx context.Context) (*network.EgressProxy, string, error) {
	policy := w.resources().Allow
	if policy == "" || policy == "open" {
		return network.StartEgressProxyWithPolicy(ctx, w.data(), network.EgressPolicyOpen)
	}
	allowed, err := domains(policy)
	if err != nil {
		return nil, "", err
	}
	path := filepath.Join(filepath.Dir(w.dir), "denied.log")
	var mu sync.Mutex
	return network.StartRestricted(ctx, w.data(), allowed, func(target string) {
		mu.Lock()
		defer mu.Unlock()
		if fi, err := os.Stat(path); err == nil && fi.Size() >= 1<<20 {
			if os.Rename(path, path+".1") != nil {
				return
			}
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s denied %q\n", time.Now().UTC().Format(time.RFC3339), target)
	})
}
