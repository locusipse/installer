package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/locusipse/installer/internal/atomicfile"
)

type registry struct {
	Default  string            `json:"default,omitempty"`
	Projects map[string]string `json:"projects"`
}

const projectUsage = "usage: ctrn forma projects [list | add NAME DIR | default NAME | remove NAME]"

var projectName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func readRegistry(home string) (registry, error) {
	r := registry{Projects: make(map[string]string)}
	b, err := os.ReadFile(filepath.Join(home, "forma-projects.json"))
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil || r.Projects == nil {
		return r, errors.New("invalid forma-projects.json")
	}
	return r, nil
}

func (r registry) resolve(name string) (string, error) {
	p, ok := r.Projects[name]
	if !ok {
		return "", fmt.Errorf("unknown Forma project %q (try ctrn forma projects)", name)
	}
	if !filepath.IsAbs(p) || !hasGraph(p) {
		return "", fmt.Errorf("registered Forma project %q unavailable at %s", name, p)
	}
	return p, nil
}

// Avoid treating special characters in a project directory as glob syntax.
func hasGraph(dir string) bool {
	root := filepath.Join(dir, "graph")
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if st, err := os.Stat(filepath.Join(root, entry.Name(), "node.json")); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func projects(home string, args []string) error {
	if len(args) == 0 || len(args) == 1 && args[0] == "list" {
		r, err := readRegistry(home)
		if err != nil {
			return err
		}
		var names []string
		for name := range r.Projects {
			names = append(names, name)
		}
		slices.Sort(names)
		if len(names) == 0 {
			fmt.Println("No registered projects. Use ctrn forma projects add NAME DIR.")
		}
		for _, name := range names {
			label := name
			if name == r.Default {
				label += " (default)"
			}
			if _, err := r.resolve(name); err != nil {
				label += " (unavailable)"
			}
			fmt.Printf("%s\t%s\n", label, r.Projects[name])
		}
		return nil
	}
	if len(args) == 1 && args[0] == "--help" {
		fmt.Println(projectUsage)
		return nil
	}
	if len(args) < 2 || !projectName.MatchString(args[1]) {
		return errors.New(projectUsage)
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(home, "forma-projects.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	r, err := readRegistry(home)
	if err != nil {
		return err
	}
	name := args[1]
	switch {
	case args[0] == "add" && len(args) == 3 && args[2] != "":
		dir, err := projectDir(args[2])
		if err != nil {
			return err
		}
		if !hasGraph(dir) {
			return fmt.Errorf("no graph/*/node.json found in %s", dir)
		}
		if old, ok := r.Projects[name]; ok && old != dir {
			return fmt.Errorf("%q already points to %s", name, old)
		}
		r.Projects[name] = dir
	case args[0] == "default" && len(args) == 2:
		if _, err := r.resolve(name); err != nil {
			return err
		}
		r.Default = name
	case args[0] == "remove" && len(args) == 2:
		if _, ok := r.Projects[name]; !ok {
			return fmt.Errorf("unknown Forma project %q", name)
		}
		delete(r.Projects, name)
		if name == r.Default {
			r.Default = ""
		}
	default:
		return errors.New(projectUsage)
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(home, "forma-projects.json"), append(b, '\n'), 0600)
}

func selectProject(home, name, path, fallback string) (string, error) {
	if path != "" {
		if name != "" {
			return "", errors.New("use either --project NAME or a project path")
		}
		return projectDir(path)
	}
	if name == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		for d := wd; ; d = filepath.Dir(d) {
			if hasGraph(d) {
				return projectDir(d)
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	r, err := readRegistry(home)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = r.Default
	}
	if name != "" {
		return r.resolve(name)
	}
	return projectDir(fallback)
}
