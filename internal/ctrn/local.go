package ctrn

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/locusipse/installer/internal/atomicfile"
)

// Local builds live outside the release updater's current and versions.
// Switch ctrn, Forma and the Explorer app together after staging succeeds.
func installLocal(user, home, self string, args []string) error {
	fs := flag.NewFlagSet("install-local", flag.ContinueOnError)
	forma := fs.String("forma", "", "built Forma executable with Explorer embedded")
	explorer := fs.String("explorer", "", "built Centurion Explorer checkout")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *forma == "" || *explorer == "" || !filepath.IsAbs(home) {
		return errors.New("usage: ctrn install-local --forma FILE --explorer DIR (absolute CENTURION_HOME required)")
	}
	if released(filepath.Join(home, "bin")) {
		return errors.New("this home uses unified releases, use ctrn update")
	}
	for _, file := range []string{self, *forma, filepath.Join(home, "bin", "centurion"), filepath.Join(home, "bin", "centuriond"), filepath.Join(home, "bin", "centurion-update"), nodePath(home)} {
		st, err := os.Stat(file)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("%s is not executable", file)
		}
	}
	root := filepath.Join(home, "tools")
	bin := filepath.Join(user, ".local", "bin")
	for _, dir := range []string{root, bin} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	lock, err := os.OpenFile(filepath.Join(root, "install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	link := filepath.Join(bin, "ctrn")
	current := filepath.Join(root, "current")
	if st, err := os.Lstat(current); err == nil && st.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("refusing to replace %s", current)
	}
	dest := filepath.Join(current, "ctrn")
	old, err := os.Readlink(current)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if st, err := os.Lstat(link); !os.IsNotExist(err) {
		if err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace %s", link)
		}
		public, err := os.ReadFile(link)
		if err != nil {
			return err
		}
		installed, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(public, installed) {
			return fmt.Errorf("refusing to replace unmanaged %s", link)
		}
	}
	stage, err := os.MkdirTemp(root, "build-")
	if err != nil {
		return err
	}
	activated := false
	defer func() {
		if !activated {
			_ = os.RemoveAll(stage)
		}
	}()
	if err = copyFile(self, filepath.Join(stage, "ctrn"), 0700); err != nil {
		return err
	}
	if err = copyFile(*forma, filepath.Join(stage, "forma"), 0700); err != nil {
		return err
	}
	if err = copyApp(*explorer, filepath.Join(stage, "explorer")); err != nil {
		return err
	}
	// A relative link keeps the private tree relocatable.
	next := stage + ".link"
	if err = os.Symlink(filepath.Base(stage), next); err != nil {
		return err
	}
	defer os.Remove(next)
	if err = os.Rename(next, current); err != nil {
		return err
	}
	// Keep a regular executable on PATH. Restore the private selection if
	// the public copy fails, retaining the stage if rollback itself fails.
	if err = atomicfile.Copy(dest, link, 0700); err != nil {
		var rollback error
		if old == "" {
			rollback = os.Remove(current)
		} else {
			rollback = atomicfile.Symlink(old, current)
		}
		activated = rollback != nil
		return errors.Join(err, rollback)
	}
	activated = true
	fmt.Printf("Installed %s using %s\n", link, stage)
	return nil
}

func nodePath(home string) string {
	return filepath.Join(home, "current", "centurion-explorer", "node", "bin", "node")
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	return atomicfile.Copy(src, dst, mode)
}

// Use the installed npm production packages recorded in the checkout's
// lockfile. Installation runs offline and never runs package scripts.
func copyApp(src, dst string) error {
	var lock struct {
		Packages map[string]struct {
			Dev     bool
			Version string
		}
	}
	b, err := os.ReadFile(filepath.Join(src, "package-lock.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &lock); err != nil {
		return err
	}
	if len(lock.Packages) < 2 {
		return errors.New("missing Explorer lockfile packages")
	}
	for _, file := range []string{"package.json", "package-lock.json", "src/style.css"} {
		if err = copyFile(filepath.Join(src, file), filepath.Join(dst, file), 0600); err != nil {
			return err
		}
	}
	if err = os.CopyFS(filepath.Join(dst, "dist"), os.DirFS(filepath.Join(src, "dist"))); err != nil {
		return err
	}
	for _, file := range []string{"server.js", "server-idle.js", "prototype.html"} {
		if _, err = os.Stat(filepath.Join(dst, "dist", file)); err != nil {
			return err
		}
	}
	for name, pkg := range lock.Packages {
		if pkg.Dev || name == "" {
			continue
		}
		if !filepath.IsLocal(name) || filepath.Clean(name) != name || !strings.HasPrefix(name, "node_modules/") {
			return fmt.Errorf("unexpected package path %q", name)
		}
		dir := filepath.Join(src, name)
		var meta struct{ Version string }
		data, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &meta) != nil || meta.Version != pkg.Version {
			return fmt.Errorf("%s differs from lockfile", name)
		}
		if err = os.CopyFS(filepath.Join(dst, name), os.DirFS(dir)); err != nil {
			return err
		}
	}
	return nil
}
