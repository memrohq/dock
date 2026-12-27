package main

import (
	"errors"
	"fmt"
)

var templates = map[string]string{
	"claude": "@anthropic-ai/claude-code@2.1.358",
	"codex":  "@openai/codex@0.180.0",
	"gemini": "@google/gemini-cli@0.74.1",
}

// No provider settings, credentials or arbitrary installer arguments cross
// the host boundary. Only the executable name goes into recovery config.
func createAgent(args []string, invoke func([]string) error) error {
	if len(args) != 3 || args[1] != "--type" || templates[args[2]] == "" || !validName.MatchString(args[0]) || args[0] == defaultName {
		return errors.New("use dock agent create NAME --type claude|codex|gemini")
	}
	name, program := args[0], args[2]
	if err := invoke([]string{"create", name}); err != nil {
		return err
	}
	for _, cmd := range [][]string{
		{"run", "npm", "install", "-g", "--no-audit", "--no-fund", templates[program]},
		{"run", program, "--version"},
		{"agent", "enable", program},
		{"up"},
	} {
		if err := invoke(append([]string{"-w", name}, cmd...)); err != nil {
			return fmt.Errorf("workspace %s retained; %s failed: %w", name, cmd[0], err)
		}
	}
	fmt.Printf("Sign in inside the workspace: dock -w %s shell, then tmux attach -t dock-agent\n", name)
	return nil
}
