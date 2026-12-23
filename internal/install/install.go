// Package install installs, updates, checks and uninstalls one Centurion
// home directory. An install is a transaction: it holds a lock on the home
// directory, removes staging left by an earlier run, stages and verifies
// every archive, checks every bin/ and share/ name and copies each share/
// entry beside its slot before it changes anything installed, and puts back
// current, bin/, share/ and manifest.json if a later step fails, so that a
// failed install leaves the previous one working.
//
// bin/ holds links into current. share/ holds directories the installer
// owns, copied from the release rather than linked into current, so
// that a path such as <home>/share/centurion stays valid when a tool
// resolves it and the release it came from is later removed.
package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/installer/internal/archive"
	"github.com/locusipse/installer/internal/atomicfile"
	"github.com/locusipse/installer/internal/fetch"
	"github.com/locusipse/installer/internal/manifest"
	"github.com/locusipse/installer/internal/release"
)

// Program is the installer program's name in bin/.
const Program = "centurion-update"

// shellMarker is the second line of the centurion-update script the shell
// installer wrote; a file with it is ours to replace.
const shellMarker = "# centurion-update, written by install.sh"

var (
	// ErrLocked means another install, update or uninstall holds the lock.
	ErrLocked = errors.New("another install or update is running")
	// ErrRestart means the program in bin/ was replaced by the one in the
	// release being installed; the caller runs that one instead.
	ErrRestart = errors.New("centurion-update was replaced")
)

// afterSwitch runs after current, the bin/ links and the share/ entries
// have moved; tests make it fail to exercise the putting back.
var afterSwitch = func() error { return nil }

// Installer is one run against one home directory.
type Installer struct {
	Home          string       // absolute
	Platform      string       // the assets' platform, such as darwin-arm64
	HostPlatform  string       // the platform this program runs on
	Source        fetch.Source // where releases come from
	InstallerRepo string       // owner/name of the installer's releases
	Release       string       // "" for the latest
	Self          string       // path of the running program
	// SelfUpdate makes Install first replace bin/centurion-update with the
	// copy in the release it moves to, and return ErrRestart if it did.
	SelfUpdate bool
	Log        func(format string, args ...any)
	Now        func() time.Time
}

// Result says what an install did.
type Result struct {
	Before  string // the release installed before, or ""
	Release string // the release installed now
}

func (in *Installer) say(format string, args ...any) {
	if in.Log != nil {
		in.Log(format, args...)
	}
}

func (in *Installer) path(parts ...string) string {
	return filepath.Join(append([]string{in.Home}, parts...)...)
}

// Install installs or moves to the release asked for.
func (in *Installer) Install(ctx context.Context) (Result, error) {
	if err := os.MkdirAll(in.path("versions"), 0o755); err != nil {
		return Result{}, fmt.Errorf("create %s: %w", in.path("versions"), err)
	}
	unlock, err := in.lock()
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	if err := in.cleanStaging(); err != nil {
		return Result{}, err
	}
	tmp, err := os.MkdirTemp("", "centurion-update-")
	if err != nil {
		return Result{}, fmt.Errorf("create a temporary directory: %w", err)
	}
	defer os.RemoveAll(tmp)

	m, assets, err := in.releaseManifest(ctx, tmp)
	if err != nil {
		return Result{}, err
	}
	old, err := manifest.Read(in.Home)
	if err != nil && !errors.Is(err, manifest.ErrNotInstalled) {
		return Result{}, err
	}
	if old.EntrySHA != "" && m.FormaExplorer == "" {
		return Result{}, errors.New("refusing to drop managed tools for a legacy release")
	}
	program := in.Self
	if m.FormaExplorer != "" {
		if _, err = in.entrySlot(old); err != nil {
			return Result{}, err
		}
		program, err = in.fetchProgram(ctx, m.Release, tmp, true)
		if err != nil {
			return Result{}, err
		}
	} else if in.SelfUpdate {
		replaced, err := in.updateProgram(ctx, m.Release, tmp)
		if err != nil {
			return Result{}, err
		}
		if replaced {
			return Result{}, ErrRestart
		}
	}
	res := Result{Before: old.Release, Release: m.Release}

	dest := in.path("versions", m.Release)
	var stamp []byte
	if m.FormaExplorer != "" {
		stamp, _ = json.Marshal(m)
	}
	staged := ""
	if saved, err := os.ReadFile(filepath.Join(dest, ".complete")); err == nil {
		if !bytes.Equal(stamp, saved) {
			return Result{}, fmt.Errorf("cached release %s differs from manifest", m.Release)
		}
		in.say("release %s is already unpacked", m.Release)
	} else {
		staged, err = in.stage(ctx, m.Release, assets, tmp, stamp)
		if err != nil {
			return Result{}, err
		}
	}
	root := dest
	if staged != "" {
		root = staged
	}
	if m.FormaExplorer != "" {
		if err = validateTools(root); err != nil {
			if staged != "" {
				os.RemoveAll(staged)
			}
			return Result{}, err
		}
	}
	names, err := in.checkNames(root, assets, old)
	if err != nil {
		if staged != "" {
			os.RemoveAll(staged)
		}
		return Result{}, err
	}
	if err := in.stageShares(root, assets, &names); err != nil {
		if staged != "" {
			os.RemoveAll(staged)
		}
		return Result{}, err
	}

	// Nothing installed has changed up to here: only staging, and the
	// share/.<name>.new copies beside their slots.
	newDir := false
	if staged != "" {
		if err := os.RemoveAll(dest); err != nil {
			os.RemoveAll(staged)
			in.dropStagedShares(names)
			return Result{}, fmt.Errorf("remove incomplete %s: %w", dest, err)
		}
		if err := os.Rename(staged, dest); err != nil {
			os.RemoveAll(staged)
			in.dropStagedShares(names)
			return Result{}, fmt.Errorf("move release %s into place: %w", m.Release, err)
		}
		newDir = true
	}
	previous, err := in.switchTo(m, assets, names, old, newDir, program, tmp)
	if err != nil {
		return Result{}, err
	}
	in.prune(m.Release, previous)
	return res, nil
}

// Check reports the installed and the available release. It changes nothing.
func (in *Installer) Check(ctx context.Context) error {
	tmp, err := os.MkdirTemp("", "centurion-update-")
	if err != nil {
		return fmt.Errorf("create a temporary directory: %w", err)
	}
	defer os.RemoveAll(tmp)
	m, assets, err := in.releaseManifest(ctx, tmp)
	if err != nil {
		return err
	}
	old, err := manifest.Read(in.Home)
	switch {
	case errors.Is(err, manifest.ErrNotInstalled):
		in.say("nothing is installed in %s; release %s is available", in.Home, m.Release)
	case err != nil:
		return err
	case old.Release == m.Release:
		in.say("release %s is installed and up to date", old.Release)
	default:
		in.say("release %s is available (installed: %s); run ctrn update", m.Release, old.Release)
	}
	if old.EntrySHA != "" && m.FormaExplorer == "" {
		return errors.New("legacy release lacks managed tools")
	}
	in.reportComponents(old, m, assets)
	return nil
}

// Uninstall removes the programs, the installer's share/ entries,
// versions/, current and manifest.json, and keeps data/ and config.toml.
func (in *Installer) Uninstall(ctx context.Context) error {
	old, err := manifest.Read(in.Home)
	if err != nil {
		return err
	}
	unlock, err := in.lock()
	if err != nil {
		return err
	}
	defer unlock()
	// Ask an on-demand daemon to stop first, if this release's CLI can, so
	// that it is not left running from programs about to be removed. Its
	// failure changes nothing.
	if cli := in.path("bin", "centurion"); isExecutable(cli) {
		sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_ = exec.CommandContext(sctx, cli, "serve", "stop").Run()
		cancel()
	}
	if old.EntrySHA != "" {
		entry, err := in.entrySlot(old)
		if err != nil {
			return err
		}
		if err = ignoreMissing(os.Remove(entry)); err != nil {
			return err
		}
	}
	if err := removeOurLinks(in.path("bin")); err != nil {
		return err
	}
	if err := in.removeShares(old); err != nil {
		return err
	}
	for _, p := range []string{in.path("bin", Program), in.path("current"), in.path("manifest.json")} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	os.Remove(in.path("bin"))   // only if empty
	os.Remove(in.path("share")) // only if empty
	if err := os.RemoveAll(in.path("versions")); err != nil {
		return fmt.Errorf("remove %s: %w", in.path("versions"), err)
	}
	os.Remove(in.path(".lock"))
	in.say("removed the programs from %s; kept data/ and config.toml", in.Home)
	return nil
}

func (in *Installer) lock() (func(), error) {
	p := in.path(".lock")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", p, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w in %s", ErrLocked, in.Home)
		}
		return nil, fmt.Errorf("lock %s: %w", p, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// cleanStaging removes staging directories an earlier run left behind.
// It runs under the lock, so none of them is in use.
func (in *Installer) cleanStaging() error {
	entries, err := os.ReadDir(in.path("versions"))
	if err != nil {
		return fmt.Errorf("read %s: %w", in.path("versions"), err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".staging-") {
			if err := os.RemoveAll(in.path("versions", e.Name())); err != nil {
				return fmt.Errorf("remove %s: %w", e.Name(), err)
			}
			in.say("removed %s, left by an earlier run", e.Name())
		}
	}
	return nil
}

func (in *Installer) releaseManifest(ctx context.Context, tmp string) (release.Manifest, []release.Asset, error) {
	tag := ""
	if in.Release != "" {
		if !release.Safe(in.Release) {
			return release.Manifest{}, nil, fmt.Errorf("bad release name: %s", in.Release)
		}
		tag = "v" + in.Release
	}
	p := filepath.Join(tmp, "release.txt")
	if _, err := in.Source.Fetch(ctx, in.InstallerRepo, tag, "release.txt", p); err != nil {
		return release.Manifest{}, nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return release.Manifest{}, nil, err
	}
	defer f.Close()
	m, err := release.Parse(f)
	if err != nil {
		return release.Manifest{}, nil, err
	}
	if in.Release != "" && in.Release != m.Release {
		return release.Manifest{}, nil, fmt.Errorf("asked for release %s, but the manifest is for %s", in.Release, m.Release)
	}
	assets, err := m.For(in.Platform)
	if err != nil {
		return release.Manifest{}, nil, err
	}
	return m, assets, nil
}

// updateProgram puts the release's own copy of this program in bin/ when it
// differs from the running one, after checking it against SHA256SUMS.
func (in *Installer) updateProgram(ctx context.Context, rel, tmp string) (bool, error) {
	program, err := in.fetchProgram(ctx, rel, tmp, false)
	if err != nil {
		return false, err
	}
	want, err := fetch.SHA256(program)
	if err != nil {
		return false, err
	}
	self, err := fetch.SHA256(in.Self)
	if err != nil {
		return false, fmt.Errorf("hash the running program: %w", err)
	}
	if self == want {
		return false, nil
	}
	if err := in.checkProgramSlot(); err != nil {
		return false, err
	}
	if err := os.MkdirAll(in.path("bin"), 0o755); err != nil {
		return false, err
	}
	if err := atomicfile.Copy(program, in.path("bin", Program), 0o755); err != nil {
		return false, err
	}
	in.say("replaced %s with the copy in release %s", Program, rel)
	return true, nil
}

func (in *Installer) fetchProgram(ctx context.Context, rel, tmp string, unified bool) (string, error) {
	name := Program + "-" + in.HostPlatform
	dir := filepath.Join(tmp, "program")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	sumsPath := filepath.Join(dir, "SHA256SUMS")
	if _, err := in.Source.Fetch(ctx, in.InstallerRepo, "v"+rel, "SHA256SUMS", sumsPath); err != nil {
		return "", err
	}
	data, err := os.ReadFile(sumsPath)
	if err != nil {
		return "", err
	}
	sums, err := release.ParseSums(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	if unified {
		digest, err := fetch.SHA256(filepath.Join(tmp, "release.txt"))
		if err != nil || digest != sums["release.txt"] {
			return "", errors.New("release.txt checksum mismatch")
		}
	}
	want, ok := sums[name]
	if !ok {
		return "", fmt.Errorf("release %s has no checksum for %s: refusing to run it", rel, name)
	}
	if unified {
		if digest, err := fetch.SHA256(in.Self); err == nil && digest == want {
			return in.Self, nil
		}
	}
	got, err := in.Source.Fetch(ctx, in.InstallerRepo, "v"+rel, name, filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	if got != want {
		return "", fmt.Errorf("checksum mismatch for %s: expected %s, got %s", name, want, got)
	}
	return filepath.Join(dir, name), nil
}

func (in *Installer) stage(ctx context.Context, rel string, assets []release.Asset, tmp string, stamp []byte) (string, error) {
	staging := in.path("versions", fmt.Sprintf(".staging-%s-%d", rel, os.Getpid()))
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", staging, err)
	}
	fail := func(err error) (string, error) {
		os.RemoveAll(staging)
		return "", err
	}
	dl := filepath.Join(tmp, "download")
	if err := os.MkdirAll(dl, 0o755); err != nil {
		return fail(err)
	}
	for _, a := range assets {
		in.say("downloading %s %s (%s)", a.Component, a.Version, a.File)
		p := filepath.Join(dl, a.File)
		got, err := in.Source.Fetch(ctx, a.Repo, a.Tag, a.File, p)
		if err != nil {
			return fail(err)
		}
		if got != a.SHA256 {
			return fail(fmt.Errorf("checksum mismatch for %s: expected %s, got %s", a.File, a.SHA256, got))
		}
		dir := filepath.Join(staging, a.Component)
		if err := os.Mkdir(dir, 0o755); err != nil {
			return fail(err)
		}
		if err := unpackFile(p, dir); err != nil {
			return fail(fmt.Errorf("could not unpack %s: %w", a.File, err))
		}
		if st, err := os.Stat(filepath.Join(dir, "bin")); err != nil || !st.IsDir() {
			return fail(fmt.Errorf("%s has no bin/ directory", a.File))
		}
	}
	if err := os.WriteFile(filepath.Join(staging, ".complete"), stamp, 0o644); err != nil {
		return fail(err)
	}
	return staging, nil
}

func unpackFile(p, dir string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return archive.Unpack(f, dir)
}

// names is what the components of one release put in the home: the
// programs for bin/ and the entries for share/, by component; and what
// share/ already holds of the installer's.
type names struct {
	bins   map[string][]string
	shares map[string][]string
	// owned are the share/ entries that exist and are the installer's.
	owned map[string]bool
	// known are the share/ names whose .<name>.new and .<name>.old are
	// the installer's: those shipped, owned or listed in manifest.json.
	known map[string]bool
	// hadShare says whether share/ existed before this run.
	hadShare bool
}

// checkNames lists each component's programs and share/ entries under
// root and refuses a clash: centurion-update shipped by a component, one
// name in two components, or a bin/ or share/ entry this installer did not
// create. old is the installed manifest, which says which share/ entries
// are the installer's.
func (in *Installer) checkNames(root string, assets []release.Asset, old manifest.Manifest) (names, error) {
	owned, err := in.ownedShares(old)
	if err != nil {
		return names{}, err
	}
	n := names{bins: map[string][]string{}, shares: map[string][]string{}, owned: owned, known: map[string]bool{}}
	for name := range owned {
		n.known[name] = true
	}
	for _, name := range listedShares(old) {
		n.known[name] = true
	}
	binOwner := map[string]string{}
	shareOwner := map[string]string{}
	for _, a := range assets {
		dir := filepath.Join(root, a.Component, "bin")
		entries, err := os.ReadDir(dir)
		if err != nil {
			return names{}, fmt.Errorf("read %s: %w", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				continue // a dangling link is not a program
			}
			if name == Program {
				return names{}, fmt.Errorf("%s ships a program named %s", a.Component, Program)
			}
			if other, ok := binOwner[name]; ok {
				return names{}, fmt.Errorf("two components ship a program named %s: %s and %s", name, other, a.Component)
			}
			binOwner[name] = a.Component
			n.bins[a.Component] = append(n.bins[a.Component], name)
			if err := in.checkSlot(in.path("bin", name)); err != nil {
				return names{}, err
			}
		}
		sdir := filepath.Join(root, a.Component, "share")
		entries, err = os.ReadDir(sdir)
		if errors.Is(err, fs.ErrNotExist) {
			continue // share/ is optional
		}
		if err != nil {
			return names{}, fmt.Errorf("read %s: %w", sdir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if other, ok := shareOwner[name]; ok {
				return names{}, fmt.Errorf("two components ship a share entry named %s: %s and %s", name, other, a.Component)
			}
			shareOwner[name] = a.Component
			n.shares[a.Component] = append(n.shares[a.Component], name)
			n.known[name] = true
			if p := in.path("share", name); !owned[name] {
				if _, err := os.Lstat(p); err == nil {
					return names{}, fmt.Errorf("%s exists and was not installed here", p)
				}
			}
		}
	}
	if len(shareOwner) > 0 {
		if st, err := os.Stat(in.path("share")); err == nil && !st.IsDir() {
			return names{}, fmt.Errorf("%s exists and is not a directory", in.path("share"))
		}
	}
	if err := in.checkProgramSlot(); err != nil {
		return names{}, err
	}
	return n, nil
}

// checkSlot refuses an existing bin/ entry that is not one of this
// installer's links.
func (in *Installer) checkSlot(p string) error {
	if _, err := os.Lstat(p); err != nil {
		return nil
	}
	if t, err := os.Readlink(p); err != nil || !strings.HasPrefix(t, "../current/") {
		return fmt.Errorf("%s exists and was not installed here", p)
	}
	return nil
}

// checkProgramSlot refuses a bin/centurion-update this installer did not
// write: ours is a regular file in a home with manifest.json, or the
// shell installer's script.
func (in *Installer) checkProgramSlot() error {
	p := in.path("bin", Program)
	st, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Mode().IsRegular() {
		if _, err := os.Stat(in.path(manifest.Name)); err == nil {
			return nil
		}
		if data, err := os.ReadFile(p); err == nil && bytes.Contains(data, []byte(shellMarker)) {
			return nil
		}
	}
	return fmt.Errorf("%s exists and was not written by this installer", p)
}

// switchTo moves current, the bin/ links, the share/ entries, the program
// and manifest.json to the release, and puts all of it back if any step
// fails. Each share/ entry of the installer's is renamed to .<name>.old
// and each staged .<name>.new to <name>; the .old entries are removed
// once the whole switch has succeeded. It returns the release kept as the
// previous one.
func (in *Installer) switchTo(m release.Manifest, assets []release.Asset, nm names, old manifest.Manifest, newDir bool, program, tmp string) (string, error) {
	rel := m.Release
	cur := in.path("current")
	binDir := in.path("bin")
	oldTarget := ""
	if st, err := os.Lstat(cur); err == nil {
		if st.Mode()&fs.ModeSymlink == 0 {
			return "", fmt.Errorf("%s is not a link; refusing to replace it", cur)
		}
		oldTarget, _ = os.Readlink(cur)
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	oldLinks, err := ourLinks(binDir)
	if err != nil {
		return "", err
	}
	shareDir := in.path("share")
	// aside are the entries moved to .<name>.old, placed those moved from
	// .<name>.new to <name>.
	var aside, placed []string
	oldManifest, mErr := os.ReadFile(in.path(manifest.Name))
	hadManifest := mErr == nil

	previous := ""
	if oldTarget != "" {
		if b := filepath.Base(oldTarget); b != rel {
			previous = b
		} else {
			previous = old.PreviousRelease
		}
	}

	rollback := func(cause error) (string, error) {
		errs := []error{cause}
		errs = append(errs, removeOurLinks(binDir))
		for n, t := range oldLinks {
			errs = append(errs, os.Symlink(t, filepath.Join(binDir, n)))
		}
		for _, n := range placed {
			errs = append(errs, os.RemoveAll(filepath.Join(shareDir, n)))
		}
		for _, n := range aside {
			errs = append(errs, os.Rename(filepath.Join(shareDir, "."+n+".old"), filepath.Join(shareDir, n)))
		}
		in.dropStagedShares(nm)
		if oldTarget == "" {
			errs = append(errs, ignoreMissing(os.Remove(cur)))
		} else {
			errs = append(errs, atomicfile.Symlink(oldTarget, cur))
		}
		if hadManifest {
			errs = append(errs, atomicfile.Write(in.path(manifest.Name), oldManifest, 0o644))
		} else {
			errs = append(errs, ignoreMissing(os.Remove(in.path(manifest.Name))))
		}
		if newDir {
			errs = append(errs, os.RemoveAll(in.path("versions", rel)))
		}
		in.say("the install failed; put back the installation as it was")
		return "", errors.Join(errs...)
	}

	if err := atomicfile.Symlink(filepath.Join("versions", rel), cur); err != nil {
		return rollback(err)
	}
	if err := removeOurLinks(binDir); err != nil {
		return rollback(err)
	}
	for _, n := range sortedKeys(nm.owned) {
		if err := os.Rename(filepath.Join(shareDir, n), filepath.Join(shareDir, "."+n+".old")); err != nil {
			return rollback(fmt.Errorf("move share/%s aside: %w", n, err))
		}
		aside = append(aside, n)
	}
	var comps []manifest.Component
	for _, a := range assets {
		for _, n := range nm.bins[a.Component] {
			if err := os.Symlink(filepath.Join("..", "current", a.Component, "bin", n), filepath.Join(binDir, n)); err != nil {
				return rollback(fmt.Errorf("link %s: %w", n, err))
			}
		}
		for _, n := range nm.shares[a.Component] {
			if err := os.Rename(filepath.Join(shareDir, "."+n+".new"), filepath.Join(shareDir, n)); err != nil {
				return rollback(fmt.Errorf("move share/%s into place: %w", n, err))
			}
			placed = append(placed, n)
		}
		comps = append(comps, manifest.Component{
			Name: a.Component, Version: a.Version, Repo: a.Repo, Tag: a.Tag,
			File: a.File, SHA256: a.SHA256, Bin: nm.bins[a.Component],
			Share: nm.shares[a.Component],
		})
	}
	if err := afterSwitch(); err != nil {
		return rollback(err)
	}
	if err := in.writeConfig(); err != nil {
		return rollback(err)
	}
	var entrySHA string
	if m.FormaExplorer != "" {
		var e error
		entrySHA, e = fetch.SHA256(program)
		if e != nil {
			return rollback(e)
		}
	} else if err := in.installProgram(); err != nil {
		return rollback(err)
	}
	now := time.Now
	if in.Now != nil {
		now = in.Now
	}
	err = manifest.Write(in.Home, manifest.Manifest{
		EntrySHA: entrySHA, FormaExplorer: m.FormaExplorer, Home: in.Home, Release: rel, PreviousRelease: previous, Platform: in.Platform,
		Source: in.Source.String(), InstalledAt: now().UTC().Format("2006-01-02T15:04:05Z"),
		Components: comps,
	})
	if err != nil {
		return rollback(err)
	}
	if m.FormaExplorer != "" {
		if err := in.activateTools(old, program, tmp); err != nil {
			return rollback(err)
		}
	}
	// The install has succeeded; an entry left aside costs only space.
	for _, n := range aside {
		if err := os.RemoveAll(filepath.Join(shareDir, "."+n+".old")); err != nil {
			in.say("could not remove share/.%s.old: %v", n, err)
		}
	}
	return previous, nil
}

// installProgram copies the running program to bin/centurion-update,
// unless it is that file.
func (in *Installer) installProgram() error {
	dst := in.path("bin", Program)
	if in.Self == "" {
		return errors.New("the running program's path is unknown")
	}
	if a, err := os.Stat(in.Self); err == nil {
		if b, err := os.Stat(dst); err == nil && os.SameFile(a, b) {
			return nil
		}
	}
	return atomicfile.Copy(in.Self, dst, 0o755)
}

const config = `# Centurion configuration. The installer writes this file once and never
# overwrites it; edit it freely.

[daemon]
# How long an on-demand centuriond stays up with nothing to do.
# Running work, armed timers and connected Explorer windows keep it up
# regardless.
idle_exit = "5m"
# The database every command and Explorer use by default, relative to this
# directory. The daemon's socket, lock and log sit beside it.
database = "data/centurion.db"

[explorer]
port = 4317
`

func (in *Installer) writeConfig() error {
	if err := os.MkdirAll(in.path("data"), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(in.path("config.toml"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(config); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// prune keeps the current release and the one before it.
func (in *Installer) prune(rel, previous string) {
	entries, err := os.ReadDir(in.path("versions"))
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() || n == rel || n == previous || strings.HasPrefix(n, ".") {
			continue
		}
		if err := os.RemoveAll(in.path("versions", n)); err != nil {
			in.say("could not remove old release %s: %v", n, err)
			continue
		}
		in.say("removed old release %s", n)
	}
}

// listedShares is the share/ names manifest.json lists, leaving out any
// that is not a plain name.
func listedShares(m manifest.Manifest) []string {
	var out []string
	for _, c := range m.Components {
		for _, n := range c.Share {
			if n != "" && n != "." && n != ".." && !strings.ContainsRune(n, '/') {
				out = append(out, n)
			}
		}
	}
	return out
}

// ownedShares lists the entries of share/ that are the installer's: those
// manifest.json lists, and links into ../current/, which installers made
// before share/ entries were copies.
func (in *Installer) ownedShares(m manifest.Manifest) (map[string]bool, error) {
	dir := in.path("share")
	owned := map[string]bool{}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return owned, nil
	}
	links, err := ourLinks(dir)
	if err != nil {
		return nil, err
	}
	for n := range links {
		owned[n] = true
	}
	for _, n := range listedShares(m) {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			owned[n] = true
		}
	}
	return owned, nil
}

// stageShares removes the .<name>.new and .<name>.old entries an earlier
// run left in share/, then copies each share/ entry of the release under
// root to share/.<name>.new. On failure it removes what it copied.
func (in *Installer) stageShares(root string, assets []release.Asset, nm *names) error {
	dir := in.path("share")
	_, err := os.Lstat(dir)
	nm.hadShare = err == nil
	if nm.hadShare {
		for _, n := range sortedKeys(nm.known) {
			for _, left := range []string{"." + n + ".new", "." + n + ".old"} {
				p := filepath.Join(dir, left)
				if _, err := os.Lstat(p); err != nil {
					continue
				}
				if err := os.RemoveAll(p); err != nil {
					return fmt.Errorf("remove %s, left by an earlier run: %w", p, err)
				}
				in.say("removed share/%s, left by an earlier run", left)
			}
		}
	}
	for _, a := range assets {
		for _, n := range nm.shares[a.Component] {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				in.dropStagedShares(*nm)
				return fmt.Errorf("create %s: %w", dir, err)
			}
			src := filepath.Join(root, a.Component, "share", n)
			if err := copyTree(src, filepath.Join(dir, "."+n+".new")); err != nil {
				in.dropStagedShares(*nm)
				return fmt.Errorf("copy share/%s: %w", n, err)
			}
		}
	}
	return nil
}

// dropStagedShares removes the share/.<name>.new copies, and share/ if
// this run made it and it is empty.
func (in *Installer) dropStagedShares(nm names) {
	dir := in.path("share")
	for _, ns := range nm.shares {
		for _, n := range ns {
			os.RemoveAll(filepath.Join(dir, "."+n+".new"))
		}
	}
	if !nm.hadShare {
		os.Remove(dir) // only if empty
	}
}

// removeShares removes the installer's share/ entries and what an
// interrupted run left beside them.
func (in *Installer) removeShares(m manifest.Manifest) error {
	dir := in.path("share")
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return nil
	}
	owned, err := in.ownedShares(m)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for n := range owned {
		known[n] = true
	}
	for _, n := range listedShares(m) {
		known[n] = true
	}
	for n := range known {
		var ps []string
		if owned[n] {
			ps = append(ps, filepath.Join(dir, n))
		}
		ps = append(ps, filepath.Join(dir, "."+n+".new"), filepath.Join(dir, "."+n+".old"))
		for _, p := range ps {
			if err := os.RemoveAll(p); err != nil {
				return fmt.Errorf("remove %s: %w", p, err)
			}
		}
	}
	return nil
}

// copyTree copies src to dst, which must not exist: regular files with
// their permissions, directories, and links as links. It refuses any other
// kind of file. Nothing is hard-linked, so neither copy changes the other.
func copyTree(src, dst string) error {
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	mode := st.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		t, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(t, dst)
	case mode.IsDir():
		if err := os.Mkdir(dst, 0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return os.Chmod(dst, mode.Perm())
	case mode.IsRegular():
		return copyFile(src, dst, mode.Perm())
	default:
		return fmt.Errorf("%s is not a regular file, directory or link", src)
	}
}

func copyFile(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("copy %s: %w", src, err)
	}
	if err := out.Chmod(perm); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ourLinks lists the links in dir that point into ../current/.
func ourLinks(dir string) (map[string]string, error) {
	links := map[string]string{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return links, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 {
			continue
		}
		t, err := os.Readlink(filepath.Join(dir, e.Name()))
		if err == nil && strings.HasPrefix(t, "../current/") {
			links[e.Name()] = t
		}
	}
	return links, nil
}

func removeOurLinks(dir string) error {
	links, err := ourLinks(dir)
	if err != nil {
		return err
	}
	for n := range links {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			return fmt.Errorf("remove %s: %w", n, err)
		}
	}
	return nil
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
}
