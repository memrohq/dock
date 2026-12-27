package main

import (
	"errors"
	"reflect"
	"testing"
)

func TestAgentTemplates(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "not-a-real-key")
	for _, agent := range []string{"claude", "codex", "gemini"} {
		var calls [][]string
		err := createAgent([]string{"demo", "--type", agent}, func(args []string) error { calls = append(calls, args); return nil })
		if err != nil || len(calls) != 5 || calls[1][len(calls[1])-1] != templates[agent] || !reflect.DeepEqual(calls[3], []string{"-w", "demo", "agent", "enable", agent}) || calls[4][2] != "up" {
			t.Fatal(err, calls)
		}
	}
}
func TestInvalidTemplateDoesNothing(t *testing.T) {
	for _, args := range [][]string{nil, {"default", "--type", "claude"}, {"a", "--type", "custom"}, {"a", "--type", "codex", "--token", "secret"}, {"a;", "--type", "gemini"}} {
		if createAgent(args, func([]string) error { t.Fatal("unexpected invocation"); return nil }) == nil {
			t.Fatal(args)
		}
	}
}
func TestFailedInstallationDoesNotEnableRecovery(t *testing.T) {
	calls := 0
	err := createAgent([]string{"demo", "--type", "codex"}, func([]string) error {
		calls++
		if calls == 2 {
			return errors.New("offline")
		}
		return nil
	})
	if err == nil || calls != 2 {
		t.Fatal(err, calls)
	}
}
