package main

import (
	"strings"
	"testing"
)

func TestContainerIdentity(t *testing.T) {
	valid := strings.Repeat("a0", 32)
	if !idPattern.MatchString(valid) {
		t.Fatal("full Docker ID rejected")
	}
	for _, id := range []string{"", valid[:12], valid + "\n" + valid, valid + " ", "-it", valid + ";echo"} {
		if idPattern.MatchString(id) || connectSSH(id, nil) == nil {
			t.Fatalf("accepted invalid container ID %q", id)
		}
	}
}
