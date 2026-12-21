// Package ctrn dispatches to the installer and locally installed Explorers.
package ctrn

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/locusipse/installer/internal/cli"
)

const help = `Usage:
  ctrn install-local --forma FILE --explorer DIR   Install prebuilt local tools
  ctrn ps                                    List managed services without waking them
  ctrn stop (--all|explorer|centurion|forma) [--force]
  ctrn centurion [args...]                   Forward to the Centurion CLI
  ctrn forma projects [list | add NAME DIR | default NAME | remove NAME]
  ctrn forma --project NAME COMMAND          Run Forma from a registered directory
  ctrn forma [args...]                       Forward to the Forma CLI
  ctrn cli [args...]                         Forward even reserved subcommands
  ctrn check [update options]                 Compare the installed and available components
  ctrn update [update options]                Update the full release together
  ctrn centurion explorer [--port N]          Open Centurion Explorer
  ctrn forma explorer [--port N] [project]    Open Forma Explorer
  ctrn explorer [project]                     Open both Explorers

Use --project NAME instead of a Forma path for a registered project.
Use --no-open to print the URLs without opening a browser.
The servers run on loopback and exit after five idle minutes.
`

type settings struct {
	CenturionServer string `json:"centurionServer"`
	CenturionPort   int    `json:"centurionPort"`
	FormaProject    string `json:"formaProject"`
	FormaPort       int    `json:"formaPort"`
}

var buildVersion string

// Main handles the public name of the installer binary.
func Main(version string) {
	buildVersion = version
	if err := run(filepath.Base(os.Args[0]), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ctrn:", err)
		os.Exit(1)
	}
}

func replace(program string, args []string) error {
	return syscall.Exec(program, append([]string{program}, args...), os.Environ())
}

func run(name string, args []string) error {
	user, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	home := os.Getenv("CENTURION_HOME")
	if home == "" {
		home = filepath.Join(user, ".centurion")
	}
	bin := filepath.Join(home, "bin")
	if name == "centurion" {
		if len(args) == 0 || args[0] != "explorer" {
			return replace(filepath.Join(bin, "centurion"), args)
		}
		args = append([]string{"centurion"}, args...)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Print(help)
		return nil
	}
	dir := filepath.Join(home, "run", "ctrn")
	config := filepath.Join(home, "ctrn.json")
	tools := filepath.Join(home, "tools", "current")
	// Existing standalone installations can still manage their sessions.
	if _, err := os.Stat(tools); os.IsNotExist(err) && !released(bin) {
		if _, err := os.Stat(config); os.IsNotExist(err) && home == filepath.Join(user, ".centurion") {
			legacy := filepath.Join(user, ".config", "ctrn")
			if _, err := os.Stat(legacy); err == nil {
				dir = legacy
				config = filepath.Join(legacy, "config.json")
			}
		}
	}
	product := args[0]
	args = args[1:]
	switch product {
	case "install-local":
		self, err := os.Executable()
		if err != nil {
			return err
		}
		return installLocal(user, home, self, args)
	case "ps", "stop":
		return manage(dir, filepath.Join(bin, "centurion"), product, args)
	case "cli", "centurion-cli":
		return replace(filepath.Join(bin, "centurion"), args)
	case "update", "check":
		if product == "check" {
			for _, a := range args {
				if strings.HasPrefix(strings.TrimLeft(a, "-"), "check=") || a == "--" {
					return errors.New("invalid check option")
				}
			}
			args = append([]string{"--check"}, args...)
		}
		os.Exit(cli.Run(context.Background(), args, os.Stdout, os.Stderr, buildVersion))
		return nil
	case "centurion", "forma":
		if product == "forma" && len(args) > 0 && args[0] == "projects" {
			return projects(home, args[1:])
		}
		if len(args) == 0 || args[0] != "explorer" {
			if product == "centurion" {
				return replace(filepath.Join(bin, "centurion"), args)
			}
			program, err := formaBinary(bin)
			if err != nil {
				return err
			}
			if len(args) > 0 && args[0] == "--project" {
				if len(args) < 3 || args[1] == "" {
					return errors.New("usage: ctrn forma --project NAME COMMAND")
				}
				dir, err := selectProject(home, args[1], "", "")
				if err != nil {
					return err
				}
				if err = os.Chdir(dir); err != nil {
					return err
				}
				args = args[2:]
			}
			return replace(program, args)
		}
		args = args[1:]
	case "explorer":
	default:
		return fmt.Errorf("unknown command %q (try ctrn --help)", product)
	}
	fs := flag.NewFlagSet("explorer", flag.ContinueOnError)
	projectName := fs.String("project", "", "registered Forma project")
	noOpen := fs.Bool("no-open", false, "print the URL without opening the browser")
	port := fs.Int("port", 0, "override the port for one Explorer")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 1 || (product == "centurion" && (fs.NArg() > 0 || *projectName != "")) || *port < 0 || *port > 65535 || (product == "explorer" && *port != 0) {
		return errors.New("invalid project or port (try ctrn --help)")
	}
	cfg := settings{CenturionPort: 4317, FormaPort: 7457}
	data, err := os.ReadFile(config)
	if err == nil {
		if err = json.Unmarshal(data, &cfg); err != nil {
			return fmt.Errorf("%s: %w", config, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if *port != 0 {
		if product == "forma" {
			cfg.FormaPort = *port
		} else {
			cfg.CenturionPort = *port
		}
	}
	var apps []app
	managed := false
	if cfg.CenturionServer == "" && !released(bin) {
		if _, err := os.Lstat(tools); !os.IsNotExist(err) {
			managed = true
			cfg.CenturionServer = filepath.Join(tools, "explorer", "dist", "server.js")
		}
	}
	if product != "forma" {
		c := exec.Command(filepath.Join(bin, "centurion-explorer"))
		if cfg.CenturionServer != "" {
			node := "node"
			if managed {
				node = nodePath(home)
			}
			c = exec.Command(node, cfg.CenturionServer)
			c.Dir = filepath.Dir(filepath.Dir(cfg.CenturionServer))
		}
		c.Env = append(os.Environ(), "CENTURION_HOME="+home, "PORT="+strconv.Itoa(cfg.CenturionPort), "PATH="+bin+":"+os.Getenv("PATH"))
		for k, v := range map[string]string{"EXPLORER_CENTURION": filepath.Join(bin, "centurion"), "EXPLORER_CENTURION_STORE": filepath.Join(home, "data", "centurion-store.db"), "EXPLORER_IDLE_EXIT": "5m"} {
			if os.Getenv(k) == "" {
				c.Env = append(c.Env, k+"="+v)
			}
		}
		if cfg.CenturionServer == "" && os.Getenv("CENTURION_DATABASE") != "" && os.Getenv("EXPLORER_CENTURION_DATABASE") == "" {
			db, err := filepath.Abs(os.Getenv("CENTURION_DATABASE"))
			if err != nil {
				return err
			}
			c.Env = append(c.Env, "EXPLORER_CENTURION_DATABASE="+db)
		}
		if cfg.CenturionServer != "" {
			db := os.Getenv("EXPLORER_CENTURION_DATABASE")
			if db == "" {
				db = os.Getenv("CENTURION_DATABASE")
			}
			if db == "" {
				db = filepath.Join(home, "data", "centurion.db")
			}
			db, err = filepath.Abs(db)
			if err != nil {
				return err
			}
			c.Env = append(c.Env, "EXPLORER_CENTURION_DATABASE="+db, "EXPLORER_SOCKET="+db+".sock", "EXPLORER_DAEMON_COMMAND="+filepath.Join(bin, "centuriond"), "EXPLORER_DAEMON_IDLE_EXIT=5m", "EXPLORER_SCOPE=local")
		}
		apps = append(apps, app{"Centurion", cfg.CenturionPort, home + "|" + cfg.CenturionServer + "|" + os.Getenv("EXPLORER_CENTURION_DATABASE") + "|" + os.Getenv("CENTURION_DATABASE"), c, "Centurion Explorer at "})
	}
	if product != "centurion" {
		project, err := selectProject(home, *projectName, fs.Arg(0), cfg.FormaProject)
		if err != nil {
			return err
		}
		program, err := formaBinary(bin)
		if err != nil {
			return err
		}
		c := exec.Command(program, "serve", project, "--port", strconv.Itoa(cfg.FormaPort), "--idle-exit", "5m")
		apps = append(apps, app{"Forma", cfg.FormaPort, project, c, "forma: serving at "})
	}
	if len(apps) == 2 && cfg.FormaPort == cfg.CenturionPort {
		return errors.New("the two Explorers need different ports")
	}
	var failures []error
	for _, a := range apps {
		if err := a.launch(dir, *noOpen); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", a.name, err))
		}
	}
	return errors.Join(failures...)
}

func projectDir(named string) (string, error) {
	if named == "" {
		return "", errors.New("provide a Forma project folder or run inside one")
	}
	abs, err := filepath.Abs(named)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	if filepath.Base(resolved) == "graph" {
		if hasGraph(filepath.Dir(resolved)) {
			return filepath.Dir(resolved), nil
		}
	}
	return resolved, nil
}

// A direct forma explorer invocation identifies the invoking binary.
// Prefer an installed component over a standalone Forma on PATH.
func formaBinary(bin string) (string, error) {
	if override := os.Getenv("CTRN_FORMA_BIN"); override != "" {
		return exec.LookPath(override)
	}
	if released(bin) {
		return exec.LookPath(filepath.Join(bin, "forma"))
	}
	tools := filepath.Join(filepath.Dir(bin), "tools", "current")
	if _, err := os.Lstat(tools); !os.IsNotExist(err) {
		return exec.LookPath(filepath.Join(tools, "forma"))
	}
	local := filepath.Join(bin, "forma")
	if _, err := os.Lstat(local); !os.IsNotExist(err) {
		return exec.LookPath(local)
	}
	return exec.LookPath("forma")
}

// A coordinated release supersedes a previous install-local overlay.
func released(bin string) bool {
	_, err := os.Stat(filepath.Join(filepath.Dir(bin), "current", "forma", "bin", "forma"))
	return err == nil
}
