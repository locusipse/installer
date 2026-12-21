package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/locusipse/installer/internal/atomicfile"
	"github.com/locusipse/installer/internal/fetch"
	"github.com/locusipse/installer/internal/manifest"
	"github.com/locusipse/installer/internal/release"
)

// EntryPath returns the public command for the selected home. An isolated
// --home must not replace the user's command. Compare directory identities
// because os.Executable resolves aliases such as /var and /private/var.
func EntryPath(home string) (string, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	selected, err := os.Stat(home)
	if err != nil {
		return "", err
	}
	matches := func(p string) bool { st, e := os.Stat(p); return e == nil && os.SameFile(st, selected) }
	if !matches(filepath.Join(user, ".centurion")) && !matches(os.Getenv("CENTURION_HOME")) {
		return filepath.Join(home, "commands", "ctrn"), nil
	}
	return filepath.Join(user, ".local", "bin", "ctrn"), nil
}

func (in *Installer) entrySlot(old manifest.Manifest) (string, error) {
	p, err := EntryPath(in.Home)
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return "", err
	}
	if st.Mode().IsRegular() {
		want := old.EntrySHA
		if want == "" {
			want, _ = fetch.SHA256(in.path("tools", "current", "ctrn"))
		}
		if got, err := fetch.SHA256(p); err == nil && got == want {
			return p, nil
		}
	}
	return "", fmt.Errorf("refusing to replace unmanaged %s", p)
}

// Tests can inject a failure after the private updater has been replaced.
var copyPublic = atomicfile.Copy

// Public activation is the last fallible step. If it fails, restore the
// private updater before the caller rolls back the component switch.
func (in *Installer) activateTools(old manifest.Manifest, program, tmp string) error {
	entry, err := in.entrySlot(old)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		return err
	}
	dst := in.path("bin", Program)
	previous := filepath.Join(tmp, "old-updater")
	st, err := os.Stat(dst)
	if err == nil {
		if err = atomicfile.Copy(dst, previous, 0700); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err = atomicfile.Copy(program, dst, 0755); err != nil {
		return err
	}
	if err = copyPublic(program, entry, 0700); err != nil {
		if st == nil {
			return errors.Join(err, os.Remove(dst))
		}
		return errors.Join(err, atomicfile.Copy(previous, dst, st.Mode().Perm()))
	}
	return nil
}

func validateTools(root string) error {
	for _, name := range []string{"centurion/bin/centurion", "centurion/bin/centuriond", "centurion-explorer/bin/centurion-explorer", "forma/bin/forma"} {
		if !isExecutable(filepath.Join(root, name)) {
			return fmt.Errorf("release missing executable %s", name)
		}
	}
	return nil
}

func (in *Installer) reportComponents(old manifest.Manifest, m release.Manifest, assets []release.Asset) {
	versions := map[string]string{}
	for _, c := range old.Components {
		versions[c.Name] = c.Version
	}
	if old.EntrySHA != "" {
		versions["ctrn"] = old.Release
	}
	if old.FormaExplorer != "" {
		versions["forma-explorer"] = old.FormaExplorer
	}
	if old.EntrySHA == "" && isExecutable(in.path("tools", "current", "ctrn")) {
		if m.FormaExplorer == "" {
			in.say("this base release does not update the local ctrn, Centurion Explorer, Forma or Forma Explorer")
		} else {
			for _, name := range []string{"ctrn", "centurion-explorer", "forma", "forma-explorer"} {
				versions[name] = "local build"
			}
		}
	}
	show := func(name, to string) {
		from := versions[name]
		if from == "" {
			from = "unmanaged"
		}
		in.say("%s: %s -> %s", name, from, to)
	}
	if m.FormaExplorer != "" {
		show("ctrn", m.Release)
	}
	for _, a := range assets {
		show(a.Component, a.Version)
	}
	if m.FormaExplorer != "" {
		show("forma-explorer", m.FormaExplorer)
	}
}
