package main

import "testing"

func TestAllowlist(t *testing.T) {
	l, e := defaults().parsed([]string{"--allow", "GitHub.com,registry.npmjs.org", "--cpus", "2"})
	if e != nil || l.Allow != "github.com,registry.npmjs.org" || l.CPUs != 2 {
		t.Fatal(l, e)
	}
	for _, s := range []string{"", "*.example.org", "127.0.0.1", "user@example.org", "a.b:443", "a..b", "example.org,", "-bad.com", "x.y\n"} {
		if _, e := l.parsed([]string{"--allow", s}); e == nil {
			t.Fatal(s)
		}
	}
	if a, e := domains("none"); e != nil || a == nil || len(a) != 0 {
		t.Fatal(a, e)
	}
	if a, e := domains("open"); e != nil || a != nil {
		t.Fatal(a, e)
	}
}
