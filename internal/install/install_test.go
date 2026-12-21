package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/locusipse/installer/internal/fetch"
	"github.com/locusipse/installer/internal/manifest"
)

const plat = "testos-testarch"

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func tgz(t *testing.T, programs map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(programs))
	for n := range programs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		body := []byte("#!/bin/sh\necho " + programs[n] + "\n")
		path := "bin/" + n
		if strings.HasPrefix(n, "share/") {
			path = n // a share/ entry: its key is its path in the archive
		}
		tw.WriteHeader(&tar.Header{Name: path, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write(body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// fakeRelease writes release NAME into a new directory: one archive per
// component, release.txt, a program for the host and SHA256SUMS.
func fakeRelease(t *testing.T, name string, comps map[string]map[string]string, prog []byte) string {
	t.Helper()
	d := t.TempDir()
	lines := []string{"format 1", "release " + name}
	cs := make([]string, 0, len(comps))
	for c := range comps {
		cs = append(cs, c)
	}
	sort.Strings(cs)
	sums := ""
	for _, c := range cs {
		file := fmt.Sprintf("%s-%s-%s.tar.gz", c, name, plat)
		data := tgz(t, comps[c])
		os.WriteFile(filepath.Join(d, file), data, 0o644)
		lines = append(lines, fmt.Sprintf("asset %s %s %s locusipse/%s v%s %s %s", c, name, plat, c, name, file, sum(data)))
	}
	os.WriteFile(filepath.Join(d, "release.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	if prog != nil {
		os.WriteFile(filepath.Join(d, Program+"-"+plat), prog, 0o755)
		sums += sum(prog) + "  " + Program + "-" + plat + "\n"
	}
	os.WriteFile(filepath.Join(d, "SHA256SUMS"), []byte(sums), 0o644)
	return d
}

// withShare is standard(name) with Centurion's archive also shipping
// share/centurion/plugin.json, the way the real one ships its plugin.
func withShare(name string) map[string]map[string]string {
	c := standard(name)
	c["centurion"]["share/centurion/plugin.json"] = "plugin-" + name
	return c
}

func standard(name string) map[string]map[string]string {
	return map[string]map[string]string{
		"centurion":          {"centurion": "c-" + name, "centuriond": "d-" + name},
		"centurion-explorer": {"centurion-explorer": "e-" + name},
	}
}

type fixture struct {
	home, self string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	self := filepath.Join(root, "self")
	os.WriteFile(self, []byte("program v1"), 0o755)
	return fixture{home: filepath.Join(root, "home"), self: self}
}

func (f fixture) installer(dir string) *Installer {
	return &Installer{
		Home: f.home, Platform: plat, HostPlatform: plat,
		Source: fetch.Dir{Path: dir}, Self: f.self,
	}
}

// snapshot is everything outside versions/ that an install may change.
func (f fixture) snapshot(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	cur, _ := os.Readlink(filepath.Join(f.home, "current"))
	fmt.Fprintf(&b, "current=%s\n", cur)
	entries, _ := os.ReadDir(filepath.Join(f.home, "bin"))
	for _, e := range entries {
		l, _ := os.Readlink(filepath.Join(f.home, "bin", e.Name()))
		fmt.Fprintf(&b, "bin/%s -> %s\n", e.Name(), l)
	}
	share := filepath.Join(f.home, "share")
	filepath.WalkDir(share, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == share {
			return nil
		}
		rel, _ := filepath.Rel(f.home, p)
		st, _ := os.Lstat(p)
		switch {
		case st.Mode()&os.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			fmt.Fprintf(&b, "%s -> %s\n", rel, l)
		case st.IsDir():
			fmt.Fprintf(&b, "%s/ %v\n", rel, st.Mode().Perm())
		default:
			body, _ := os.ReadFile(p)
			fmt.Fprintf(&b, "%s %v %q\n", rel, st.Mode().Perm(), body)
		}
		return nil
	})
	m, _ := os.ReadFile(filepath.Join(f.home, "manifest.json"))
	b.Write(m)
	vs, _ := os.ReadDir(filepath.Join(f.home, "versions"))
	for _, v := range vs {
		fmt.Fprintf(&b, "versions/%s\n", v.Name())
	}
	return b.String()
}

func TestInstallAndMove(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx)
	if err != nil || res.Before != "" || res.Release != "1" {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = f.installer(fakeRelease(t, "2", standard("2"), nil)).Install(ctx)
	if err != nil || res.Before != "1" {
		t.Fatalf("%+v %v", res, err)
	}
	m, err := manifest.Read(f.home)
	if err != nil || m.Release != "2" || m.PreviousRelease != "1" {
		t.Fatalf("%+v %v", m, err)
	}
	if got, _ := os.ReadFile(filepath.Join(f.home, "bin", Program)); string(got) != "program v1" {
		t.Fatalf("program in bin/: %q", got)
	}
}

func TestClashFailsBeforeAnythingChanges(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		comps map[string]map[string]string
		err   string
	}{
		{"one name in two components", map[string]map[string]string{
			"centurion": {"centurion": "c"}, "centurion-explorer": {"centurion": "e"},
		}, "two components ship a program named centurion"},
		{"a component ships the installer", map[string]map[string]string{
			"centurion": {"centurion": "c", Program: "x"},
		}, "ships a program named centurion-update"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx); err != nil {
				t.Fatal(err)
			}
			before := f.snapshot(t)
			_, err := f.installer(fakeRelease(t, "2", tc.comps, nil)).Install(ctx)
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("got %v, want %q", err, tc.err)
			}
			if after := f.snapshot(t); after != before {
				t.Fatalf("changed:\n%s\nwas:\n%s", after, before)
			}
		})
	}
}

func TestForeignBinEntryIsNeverReplaced(t *testing.T) {
	f := newFixture(t)
	os.MkdirAll(filepath.Join(f.home, "bin"), 0o755)
	os.WriteFile(filepath.Join(f.home, "bin", "centuriond"), []byte("mine"), 0o755)
	_, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(context.Background())
	if err == nil || !strings.Contains(err.Error(), "was not installed here") {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.home, "current")); err == nil {
		t.Fatal("current was created")
	}
}

func TestStagingLeftByAnEarlierRunIsRemoved(t *testing.T) {
	f := newFixture(t)
	left := filepath.Join(f.home, "versions", ".staging-9-999")
	os.MkdirAll(filepath.Join(left, "centurion"), 0o755)
	if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); err == nil {
		t.Fatal("staging directory was left")
	}
}

func TestFailureAfterTheSwitchPutsEverythingBack(t *testing.T) {
	ctx := context.Background()

	t.Run("update", func(t *testing.T) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		afterSwitchFails(t)
		_, err := f.installer(fakeRelease(t, "2", standard("2"), nil)).Install(ctx)
		if err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Fatal(err)
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("not put back:\n%s\nwas:\n%s", after, before)
		}
	})
	t.Run("first install", func(t *testing.T) {
		f := newFixture(t)
		afterSwitchFails(t)
		if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx); err == nil {
			t.Fatal("no error")
		}
		for _, p := range []string{"current", "manifest.json", "versions/1", "bin/centurion"} {
			if _, err := os.Lstat(filepath.Join(f.home, p)); err == nil {
				t.Errorf("%s left behind", p)
			}
		}
	})
}

func TestChecksumMismatchLeavesTheInstalledRelease(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	before := f.snapshot(t)
	d := fakeRelease(t, "2", standard("2"), nil)
	os.WriteFile(filepath.Join(d, "centurion-2-"+plat+".tar.gz"), []byte("truncated"), 0o644)
	_, err := f.installer(d).Install(ctx)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatal(err)
	}
	if after := f.snapshot(t); after != before {
		t.Fatalf("changed:\n%s\nwas:\n%s", after, before)
	}
}

func TestASecondRunIsRefusedWhileTheLockIsHeld(t *testing.T) {
	f := newFixture(t)
	os.MkdirAll(f.home, 0o755)
	lf, err := os.OpenFile(filepath.Join(f.home, ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	_, err = f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(context.Background())
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("got %v, want ErrLocked", err)
	}
}

func TestTheProgramReplacesItselfFromTheRelease(t *testing.T) {
	ctx := context.Background()
	t.Run("a different program is put in bin/ and run", func(t *testing.T) {
		f := newFixture(t)
		in := f.installer(fakeRelease(t, "2", standard("2"), []byte("program v2")))
		in.SelfUpdate = true
		if _, err := in.Install(ctx); !errors.Is(err, ErrRestart) {
			t.Fatalf("got %v, want ErrRestart", err)
		}
		got, _ := os.ReadFile(filepath.Join(f.home, "bin", Program))
		if string(got) != "program v2" {
			t.Fatalf("bin/%s holds %q", Program, got)
		}
		if _, err := os.Lstat(filepath.Join(f.home, "current")); err == nil {
			t.Fatal("components were installed before the restart")
		}
	})
	t.Run("the same program carries on", func(t *testing.T) {
		f := newFixture(t)
		in := f.installer(fakeRelease(t, "2", standard("2"), []byte("program v1")))
		in.SelfUpdate = true
		if _, err := in.Install(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a program with no checksum is refused", func(t *testing.T) {
		f := newFixture(t)
		d := fakeRelease(t, "2", standard("2"), []byte("program v2"))
		os.WriteFile(filepath.Join(d, "SHA256SUMS"), nil, 0o644)
		in := f.installer(d)
		in.SelfUpdate = true
		if _, err := in.Install(ctx); err == nil || !strings.Contains(err.Error(), "no checksum for") {
			t.Fatal(err)
		}
	})
}

func TestUninstallKeepsDataAndConfig(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	in := f.installer(fakeRelease(t, "1", standard("1"), nil))
	if _, err := in.Install(ctx); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(f.home, "data", "centurion.db"), []byte("db"), 0o644)
	if err := in.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(f.home)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "config.toml,data" {
		t.Fatalf("left %v", names)
	}
}

// shareNames lists <home>/share, dot entries included.
func (f fixture) shareNames(t *testing.T) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(f.home, "share"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// isShareDir fails the test unless <home>/share/NAME is a directory, not a
// link, whose plugin.json holds WANT.
func (f fixture) isShareDir(t *testing.T, name, want string) {
	t.Helper()
	p := filepath.Join(f.home, "share", name)
	st, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsDir() {
		t.Fatalf("share/%s is %v, not a directory", name, st.Mode())
	}
	body, err := os.ReadFile(filepath.Join(p, "plugin.json"))
	if err != nil || !strings.Contains(string(body), want) {
		t.Fatalf("share/%s/plugin.json = %q, %v; want %q", name, body, err, want)
	}
}

func afterSwitchFails(t *testing.T) {
	old := afterSwitch
	afterSwitch = func() error { return errors.New("disk full") }
	t.Cleanup(func() { afterSwitch = old })
}

func TestShareEntriesAreCopiedAsDirectoriesAndListed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	f.isShareDir(t, "centurion", "plugin-1")
	copied := filepath.Join(f.home, "share", "centurion", "plugin.json")
	st, err := os.Lstat(copied)
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("plugin.json mode %v, %v; want the archive's 0755", st, err)
	}
	unpacked, err := os.Stat(filepath.Join(f.home, "versions", "1", "centurion", "share", "centurion", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(st, unpacked) {
		t.Fatal("share/centurion/plugin.json is a hard link into versions/")
	}
	if got := f.shareNames(t); fmt.Sprint(got) != "[centurion]" {
		t.Fatalf("share/ holds %v", got)
	}
	m, err := manifest.Read(f.home)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Components {
		want := []string{}
		if c.Name == "centurion" {
			want = []string{"centurion"}
		}
		if fmt.Sprint(c.Share) != fmt.Sprint(want) {
			t.Errorf("%s share = %v, want %v", c.Name, c.Share, want)
		}
	}
	// The manifest says [] and not null for a component with no share/.
	data, _ := os.ReadFile(filepath.Join(f.home, "manifest.json"))
	if strings.Contains(string(data), `"share": null`) || !strings.Contains(string(data), `"share": []`) {
		t.Errorf("manifest.json:\n%s", data)
	}
}

func TestShareEntriesAreDirectoriesThatKeepTheirPathAcrossUpdates(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Three updates: release 1 leaves versions/ after the second, which is
	// what broke a marketplace recorded through a link.
	for _, rel := range []string{"1", "2", "3"} {
		if _, err := f.installer(fakeRelease(t, rel, withShare(rel), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		f.isShareDir(t, "centurion", "plugin-"+rel)
		if got := f.shareNames(t); fmt.Sprint(got) != "[centurion]" {
			t.Fatalf("after release %s share/ holds %v", rel, got)
		}
	}
}

func TestShareEntriesAreDroppedWhenAReleaseHasNone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.installer(fakeRelease(t, "2", standard("2"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.shareNames(t); len(got) != 0 {
		t.Fatalf("share/ holds %v after a release with no share/", got)
	}
}

func TestShareEntriesLeftByAnInterruptedRunAreRemoved(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	for _, left := range []string{".centurion.new", ".centurion.old"} {
		os.MkdirAll(filepath.Join(f.home, "share", left, "stale"), 0o755)
	}
	if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	f.isShareDir(t, "centurion", "plugin-2")
	if got := f.shareNames(t); fmt.Sprint(got) != "[centurion]" {
		t.Fatalf("share/ holds %v", got)
	}
}

func TestShareCopyKeepsLinksAndRefusesOtherFiles(t *testing.T) {
	ctx := context.Background()
	// Releases 1 and 2 are installed; release 1, kept as the previous one,
	// is installed again from versions/1, where the test adds an entry.
	setup := func(t *testing.T) (fixture, string) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		return f, filepath.Join(f.home, "versions", "1", "centurion", "share", "centurion")
	}
	again := func(f fixture) error {
		in := f.installer(fakeRelease(t, "1", withShare("1"), nil))
		in.Release = "1"
		_, err := in.Install(ctx)
		return err
	}
	t.Run("a link is copied as a link", func(t *testing.T) {
		f, src := setup(t)
		os.Symlink("plugin.json", filepath.Join(src, "alias.json"))
		if err := again(f); err != nil {
			t.Fatal(err)
		}
		f.isShareDir(t, "centurion", "plugin-1")
		got, err := os.Readlink(filepath.Join(f.home, "share", "centurion", "alias.json"))
		if err != nil || got != "plugin.json" {
			t.Fatalf("alias.json -> %q, %v", got, err)
		}
	})
	t.Run("a named pipe is refused before anything changes", func(t *testing.T) {
		f, src := setup(t)
		if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o644); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		if err := again(f); err == nil || !strings.Contains(err.Error(), "pipe") {
			t.Fatalf("got %v", err)
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("changed:\n%s\nwas:\n%s", after, before)
		}
	})
}

func TestALegacyShareLinkIsReplacedByADirectory(t *testing.T) {
	ctx := context.Background()
	// legacy turns an installed home into one made before share/ entries
	// were directories: share/centurion is a link into current; LISTED says
	// whether manifest.json lists it.
	legacy := func(t *testing.T, listed bool) fixture {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(f.home, "share", "centurion")
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../current/centurion/share/centurion", p); err != nil {
			t.Fatal(err)
		}
		if !listed {
			m, err := manifest.Read(f.home)
			if err != nil {
				t.Fatal(err)
			}
			for i := range m.Components {
				m.Components[i].Share = nil
			}
			if err := manifest.Write(f.home, m); err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	for _, listed := range []bool{true, false} {
		t.Run(fmt.Sprintf("listed in manifest.json: %v", listed), func(t *testing.T) {
			f := legacy(t, listed)
			if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err != nil {
				t.Fatal(err)
			}
			f.isShareDir(t, "centurion", "plugin-2")
			if got := f.shareNames(t); fmt.Sprint(got) != "[centurion]" {
				t.Fatalf("share/ holds %v", got)
			}
		})
	}
	t.Run("a failure after the switch puts the link back", func(t *testing.T) {
		f := legacy(t, false)
		before := f.snapshot(t)
		afterSwitchFails(t)
		if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err == nil {
			t.Fatal("no error")
		}
		after := f.snapshot(t)
		if after != before || !strings.Contains(after, "share/centurion -> ../current/centurion/share/centurion") {
			t.Fatalf("not put back:\n%s\nwas:\n%s", after, before)
		}
	})
}

func TestShareClashFailsBeforeAnythingChanges(t *testing.T) {
	ctx := context.Background()
	t.Run("one entry in two components", func(t *testing.T) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		comps := withShare("2")
		comps["centurion-explorer"]["share/centurion/other.json"] = "x"
		_, err := f.installer(fakeRelease(t, "2", comps, nil)).Install(ctx)
		if err == nil || !strings.Contains(err.Error(), "two components ship a share entry named centurion") {
			t.Fatalf("got %v", err)
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("changed:\n%s\nwas:\n%s", after, before)
		}
	})
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, share string)
	}{
		{"a file the installer did not make", func(t *testing.T, share string) {
			os.WriteFile(share, []byte("mine"), 0o644)
		}},
		{"a directory the installer did not make", func(t *testing.T, share string) {
			os.Mkdir(share, 0o755)
		}},
		{"a link that is not into current", func(t *testing.T, share string) {
			os.Symlink("/somewhere/else", share)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			os.MkdirAll(filepath.Join(f.home, "share"), 0o755)
			share := filepath.Join(f.home, "share", "centurion")
			tc.setup(t, share)
			_, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx)
			if err == nil || !strings.Contains(err.Error(), "was not installed here") {
				t.Fatalf("got %v", err)
			}
			for _, p := range []string{"current", "manifest.json", "bin"} {
				if _, err := os.Lstat(filepath.Join(f.home, p)); err == nil {
					t.Errorf("%s was created", p)
				}
			}
			if _, err := os.Lstat(share); err != nil {
				t.Errorf("the entry that was not ours is gone: %v", err)
			}
			if got := f.shareNames(t); fmt.Sprint(got) != "[centurion]" {
				t.Errorf("share/ holds %v", got)
			}
		})
	}
	t.Run("a directory not in manifest.json, on update", func(t *testing.T) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		mine := filepath.Join(f.home, "share", "centurion")
		os.MkdirAll(mine, 0o755)
		os.WriteFile(filepath.Join(mine, "plugin.json"), []byte("mine"), 0o644)
		before := f.snapshot(t)
		_, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx)
		if err == nil || !strings.Contains(err.Error(), "was not installed here") {
			t.Fatalf("got %v", err)
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("changed:\n%s\nwas:\n%s", after, before)
		}
	})
}

func TestFailureAfterTheSwitchPutsTheShareEntriesBack(t *testing.T) {
	ctx := context.Background()
	t.Run("update", func(t *testing.T) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		afterSwitchFails(t)
		if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err == nil {
			t.Fatal("no error")
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("not put back:\n%s\nwas:\n%s", after, before)
		}
		f.isShareDir(t, "centurion", "plugin-1")
	})
	t.Run("update to a release with no share", func(t *testing.T) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		afterSwitchFails(t)
		if _, err := f.installer(fakeRelease(t, "2", standard("2"), nil)).Install(ctx); err == nil {
			t.Fatal("no error")
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("not put back:\n%s\nwas:\n%s", after, before)
		}
		f.isShareDir(t, "centurion", "plugin-1")
	})
	t.Run("first install", func(t *testing.T) {
		f := newFixture(t)
		afterSwitchFails(t)
		if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err == nil {
			t.Fatal("no error")
		}
		for _, p := range []string{"current", "manifest.json", "share"} {
			if _, err := os.Lstat(filepath.Join(f.home, p)); err == nil {
				t.Errorf("%s left behind", p)
			}
		}
	})
	t.Run("update from a release with no share", func(t *testing.T) {
		f := newFixture(t)
		if _, err := f.installer(fakeRelease(t, "1", standard("1"), nil)).Install(ctx); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		afterSwitchFails(t)
		if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err == nil {
			t.Fatal("no error")
		}
		if after := f.snapshot(t); after != before {
			t.Fatalf("not put back:\n%s\nwas:\n%s", after, before)
		}
		if _, err := os.Lstat(filepath.Join(f.home, "share")); err == nil {
			t.Error("share/ was left behind")
		}
	})
}

func TestUninstallRemovesTheShareEntriesAndOnlyThose(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	in := f.installer(fakeRelease(t, "1", withShare("1"), nil))
	if _, err := in.Install(ctx); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(f.home, "share", "mine")
	os.WriteFile(mine, []byte("x"), 0o644)
	// What an interrupted run leaves goes too.
	os.MkdirAll(filepath.Join(f.home, "share", ".centurion.old", "stale"), 0o755)
	if err := in.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.shareNames(t); fmt.Sprint(got) != "[mine]" {
		t.Errorf("share/ holds %v, want only the file that was not ours", got)
	}
}

func TestUninstallRemovesAnEmptyShareDirectory(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	in := f.installer(fakeRelease(t, "1", withShare("1"), nil))
	if _, err := in.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if err := in.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(f.home)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "config.toml,data" {
		t.Fatalf("left %v", names)
	}
}

func TestPublicCopyFailureRestoresAllComponents(t *testing.T) {
	f := newFixture(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CENTURION_HOME", f.home)
	install := func(name string) error {
		components := withShare(name)
		components["forma"] = map[string]string{"forma": "forma-" + name}
		program := []byte("program " + name)
		dir := fakeRelease(t, name, components, program)
		path := filepath.Join(dir, "release.txt")
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body = append(body, []byte("forma-explorer "+name+"\n")...)
		if err = os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		sums := sum(body) + "  release.txt\n" + sum(program) + "  " + Program + "-" + plat + "\n"
		if err = os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0600); err != nil {
			t.Fatal(err)
		}
		_, err = f.installer(dir).Install(t.Context())
		return err
	}
	if err := install("1"); err != nil {
		t.Fatal(err)
	}
	before := f.snapshot(t)
	saved := copyPublic
	t.Cleanup(func() { copyPublic = saved })
	copyPublic = func(string, string, os.FileMode) error { return errors.New("public slot unavailable") }
	if err := install("2"); err == nil || !strings.Contains(err.Error(), "public slot unavailable") {
		t.Fatal(err)
	}
	if after := f.snapshot(t); after != before {
		t.Fatalf("rollback mismatch: %s vs %s", before, after)
	}
	entry, err := EntryPath(f.home)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{entry, filepath.Join(f.home, "bin", Program)} {
		if got, err := os.ReadFile(name); err != nil || string(got) != "program 1" {
			t.Fatalf("%s: %s %v", name, got, err)
		}
	}
}
