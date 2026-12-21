// Package cli is centurion-update's command line: it parses the arguments,
// runs the install package and maps the outcome to an exit code.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/locusipse/installer/internal/fetch"
	"github.com/locusipse/installer/internal/install"
	"github.com/locusipse/installer/internal/manifest"
)

// Exit codes.
const (
	ExitOK     = 0 // done
	ExitFailed = 1 // the install, update, check or uninstall failed; nothing changed
	ExitUsage  = 2 // bad arguments
	ExitLocked = 3 // another run holds the home directory's lock
)

// noSelfUpdate is set when the program runs the copy it has just put in
// bin/, so that copy does not try again.
const noSelfUpdate = "CENTURION_UPDATE_NO_SELF_UPDATE"

const usage = `centurion-update installs and updates Centurion and Centurion Explorer.

  centurion-update [--release NAME] [--from-dir DIR] [--home DIR] [--modify-path]
  centurion-update --check [--release NAME] [--from-dir DIR] [--home DIR]
  centurion-update --uninstall [--home DIR]
  centurion-update install [options]   (what install.sh runs)
  centurion-update --version

Options:
  --home DIR       the home directory (default: the one this program is in,
                   else $CENTURION_HOME, else ~/.centurion)
  --release NAME   install release NAME (tag vNAME) instead of the latest
  --from-dir DIR   read release.txt and the archives from DIR, not GitHub
  --modify-path    add the public command directory to PATH in the shell's startup file
  --check          say whether a different release is available; change nothing
  --uninstall      remove the programs and the share/ entries; keep data/
                   and config.toml

Unified releases update ctrn, Centurion, Forma and both Explorers together.
Exit codes: 0 done, 1 failed (the installed release is left as it was),
2 bad arguments, 3 another run holds the lock.
`

type options struct {
	install    bool
	home       string
	release    string
	fromDir    string
	modifyPath bool
	check      bool
	uninstall  bool
	version    bool
}

// Run runs the program with args (without the program name) and returns
// its exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, version string) int {
	say := func(format string, a ...any) {
		fmt.Fprintf(stderr, "centurion-update: "+format+"\n", a...)
	}
	o, err := parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usage)
		return ExitOK
	}
	if err != nil {
		say("error: %v (try --help)", err)
		return ExitUsage
	}
	if o.version {
		fmt.Fprintln(stdout, version)
		return ExitOK
	}
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		say("error: find the running program: %v", err)
		return ExitFailed
	}
	home, err := homeDir(o, self)
	if err != nil {
		say("error: %v", err)
		return ExitUsage
	}
	host, err := hostPlatform()
	if err != nil {
		say("error: %v", err)
		return ExitFailed
	}
	platform := host
	if p := os.Getenv("CENTURION_PLATFORM"); p != "" {
		platform = p
	}
	src, err := source(ctx, o, home)
	if err != nil {
		say("error: %v", err)
		return ExitFailed
	}
	in := &install.Installer{
		Home:          home,
		Platform:      platform,
		HostPlatform:  host,
		Source:        src,
		InstallerRepo: installerRepo(src),
		Release:       o.release,
		Self:          self,
		SelfUpdate:    !o.install && os.Getenv(noSelfUpdate) == "",
		Log:           say,
	}

	switch {
	case o.uninstall:
		err = in.Uninstall(ctx)
	case o.check:
		err = in.Check(ctx)
	default:
		var res install.Result
		res, err = in.Install(ctx)
		if errors.Is(err, install.ErrRestart) {
			return restart(filepath.Join(home, "bin", install.Program), args, say)
		}
		if err == nil {
			report(res, platform, home, say)
			pathHint(home, o.modifyPath, say)
		}
	}
	switch {
	case errors.Is(err, install.ErrLocked):
		say("error: %v", err)
		return ExitLocked
	case err != nil:
		say("error: %v", err)
		return ExitFailed
	}
	return ExitOK
}

func parse(args []string) (options, error) {
	var o options
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "install":
			o.install = true
		case "update":
		default:
			return o, fmt.Errorf("unknown command: %s", args[0])
		}
		args = args[1:]
	}
	fs := flag.NewFlagSet("centurion-update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.home, "home", "", "")
	fs.StringVar(&o.release, "release", "", "")
	fs.StringVar(&o.fromDir, "from-dir", "", "")
	fs.BoolVar(&o.modifyPath, "modify-path", false, "")
	fs.BoolVar(&o.check, "check", false, "")
	fs.BoolVar(&o.uninstall, "uninstall", false, "")
	fs.BoolVar(&o.version, "version", false, "")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument: %s", fs.Arg(0))
	}
	if o.check && o.uninstall {
		return o, errors.New("--check and --uninstall exclude each other")
	}
	return o, nil
}

// homeDir picks the home directory: --home; for an update, the one this
// program is installed in; then $CENTURION_HOME; then ~/.centurion.
func homeDir(o options, self string) (string, error) {
	h := o.home
	if h == "" && !o.install {
		if filepath.Base(self) == install.Program && filepath.Base(filepath.Dir(self)) == "bin" {
			candidate := filepath.Dir(filepath.Dir(self))
			if _, err := os.Stat(filepath.Join(candidate, manifest.Name)); err == nil {
				h = candidate
			}
		}
	}
	if h == "" {
		h = os.Getenv("CENTURION_HOME")
	}
	if h == "" {
		u, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the user's home directory: %w", err)
		}
		h = filepath.Join(u, ".centurion")
	}
	if !filepath.IsAbs(h) {
		return "", fmt.Errorf("--home must be an absolute path: %s", h)
	}
	return filepath.Clean(h), nil
}

// source picks where releases come from: --from-dir; for anything but a
// fresh install, the source manifest.json records; else GitHub.
func source(ctx context.Context, o options, home string) (fetch.Source, error) {
	if o.fromDir != "" {
		d, err := filepath.Abs(o.fromDir)
		if err != nil {
			return nil, err
		}
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("no such directory: %s", o.fromDir)
		}
		return fetch.Dir{Path: d}, nil
	}
	if !o.install {
		m, err := manifest.Read(home)
		if err == nil {
			if m.Source == "github:locusipse/installer" || strings.HasPrefix(m.Source, "dir:") {
				return fetch.Parse(m.Source, "")
			}
			return fetch.Parse(m.Source, fetch.Token(ctx))
		}
		if !errors.Is(err, manifest.ErrNotInstalled) {
			return nil, err
		}
	}
	repo := os.Getenv("CENTURION_INSTALLER_REPO")
	if repo == "" {
		repo = "locusipse/installer"
	}
	if repo == "locusipse/installer" {
		return fetch.GitHub{Installer: repo}, nil
	}
	return fetch.GitHub{Installer: repo, Token: fetch.Token(ctx)}, nil
}

func installerRepo(src fetch.Source) string {
	if g, ok := src.(fetch.GitHub); ok {
		return g.Installer
	}
	return ""
}

func hostPlatform() (string, error) {
	arch := runtime.GOARCH
	switch arch {
	case "arm64":
	case "amd64":
		arch = "x86_64"
	default:
		return "", fmt.Errorf("unsupported architecture: %s", arch)
	}
	switch runtime.GOOS {
	case "darwin", "linux":
		return runtime.GOOS + "-" + arch, nil
	}
	return "", fmt.Errorf("unsupported operating system: %s", runtime.GOOS)
}

// restart replaces this process with the program just put in bin/.
func restart(program string, args []string, say func(string, ...any)) int {
	env := append(os.Environ(), noSelfUpdate+"=1")
	err := syscall.Exec(program, append([]string{program}, args...), env)
	say("error: run %s: %v", program, err)
	return ExitFailed
}

func report(res install.Result, platform, home string, say func(string, ...any)) {
	switch res.Before {
	case "":
		say("installed release %s for %s in %s", res.Release, platform, home)
	case res.Release:
		say("release %s was already installed; links and manifest refreshed", res.Release)
	default:
		say("moved from release %s to %s", res.Before, res.Release)
	}
}

func pathHint(home string, modify bool, say func(string, ...any)) {
	bin := filepath.Join(home, "bin")
	if m, err := manifest.Read(home); err == nil && m.EntrySHA != "" {
		entry, err := install.EntryPath(home)
		if err != nil {
			say("locate ctrn: %v", err)
			return
		}
		bin = filepath.Dir(entry)
	}
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p == bin {
			return
		}
	}
	line := fmt.Sprintf("export PATH=\"%s:$PATH\"", bin)
	if !modify {
		say("add %s to your PATH, for example:\n%s", bin, line)
		return
	}
	rc := startupFile()
	if data, err := os.ReadFile(rc); err == nil && strings.Contains(string(data), line) {
		return
	}
	f, err := os.OpenFile(rc, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		say("could not add %s to PATH in %s: %v", bin, rc, err)
		return
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "\n# Added by the Centurion installer\n%s\n", line); err != nil {
		say("could not add %s to PATH in %s: %v", bin, rc, err)
		return
	}
	say("added %s to PATH in %s; open a new shell", bin, rc)
}

func startupFile() string {
	u, _ := os.UserHomeDir()
	if h := os.Getenv("HOME"); h != "" {
		u = h
	}
	sh := os.Getenv("SHELL")
	switch {
	case strings.HasSuffix(sh, "/zsh"):
		if z := os.Getenv("ZDOTDIR"); z != "" {
			return filepath.Join(z, ".zshrc")
		}
		return filepath.Join(u, ".zshrc")
	case strings.HasSuffix(sh, "/bash"):
		return filepath.Join(u, ".bashrc")
	}
	return filepath.Join(u, ".profile")
}
