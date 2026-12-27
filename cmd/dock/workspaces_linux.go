package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const defaultName = "default"

var validName = regexp.MustCompile("^[a-z][a-z0-9-]{0,31}$")

func selectWorkspace(args []string) (string, []string, error) {
	name := defaultName
	if len(args) == 0 {
		return "", nil, errors.New(usage)
	}
	switch args[0] {
	case "-w", "--workspace":
		if len(args) < 3 || args[2] == "list" || args[2] == "init" || args[2] == "create" {
			return "", nil, errors.New(usage)
		}
		name, args = args[1], args[2:]
	case "create":
		if len(args) != 2 || args[1] == defaultName {
			return "", nil, errors.New("use dock create NAME (default is reserved)")
		}
		name, args = args[1], args[:1]
	case "status", "stop", "up", "shell":
		if len(args) == 2 {
			name, args = args[1], args[:1]
		}
	case "ssh":
		if len(args) > 1 && args[1] == "--" {
			args = append([]string{"ssh"}, args[2:]...)
		} else if len(args) > 1 && !strings.ContainsAny(args[1], " \t\n") {
			name, args = args[1], append([]string{"ssh"}, args[2:]...)
		}
	}
	if !validName.MatchString(name) {
		return "", nil, errors.New("use 1-32 lowercase letters, digits or hyphens starting with a letter")
	}
	return name, args, nil
}

func workspaceFor(base, name string) workspace {
	container := fmt.Sprintf("dock-local-%d", os.Getuid())
	if name != defaultName {
		container += "-" + name
		base = filepath.Join(base, "w", name)
	}
	return workspace{name: container, key: name, dir: filepath.Join(base, "workspace")}
}

func privateDir(path string, create bool) error {
	if create {
		if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("expected a private directory at " + path)
	}
	return nil
}

func (w workspace) prepare(create bool) error {
	if w.key != defaultName {
		root := filepath.Dir(w.dir)
		if err := privateDir(filepath.Dir(root), true); err != nil {
			return err
		}
		if create {
			if err := os.Mkdir(root, 0700); err != nil {
				if os.IsExist(err) {
					return fmt.Errorf("%s already exists. Use dock up %s", w.key, w.key)
				}
				return err
			}
		}
		if err := privateDir(root, false); err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("unknown workspace %q. Use dock create %s", w.key, w.key)
			}
			return err
		}
	}
	return privateDir(w.dir, true)
}

func listWorkspaces(base string) error {
	names := []string{defaultName}
	parent := filepath.Join(base, "w")
	if err := privateDir(parent, true); err != nil {
		return err
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() && validName.MatchString(e.Name()) && e.Name() != defaultName {
			names = append(names, e.Name())
		}
	}
	fmt.Printf("%-32s %-10s %s\n", "NAME", "STATUS", "AGENT")
	for _, name := range names {
		w := workspaceFor(base, name)
		l, err := loadLimits(filepath.Dir(w.dir))
		if err != nil {
			return err
		}
		w.limits = &l
		id, err := w.lookup()
		if err != nil {
			return err
		}
		status, agent := "stopped", "disabled"
		if id != "" {
			status = "running"
		}
		if argv, err := readAgent(filepath.Dir(w.dir)); err != nil {
			agent = "invalid"
		} else if argv != nil {
			agent = "configured"
			if s, ok := readStatus(w.data()); ok && id != "" {
				agent = s.describe()
			}
		}
		fmt.Printf("%-32s %-10s %s\n", name, status, agent)
	}
	return nil
}
