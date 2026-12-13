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
	entries, _ = os.ReadDir(filepath.Join(f.home, "share"))
	for _, e := range entries {
		l, _ := os.Readlink(filepath.Join(f.home, "share", e.Name()))
		fmt.Fprintf(&b, "share/%s -> %s\n", e.Name(), l)
	}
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
	afterSwitchFails := func(t *testing.T) {
		old := afterSwitch
		afterSwitch = func() error { return errors.New("disk full") }
		t.Cleanup(func() { afterSwitch = old })
	}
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

func TestShareEntriesAreLinkedAndListed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.home, "share", "centurion")
	if got, err := os.Readlink(link); err != nil || got != "../current/centurion/share/centurion" {
		t.Fatalf("share/centurion -> %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(link, "plugin.json")); err != nil {
		t.Fatalf("the link does not reach the entry: %v", err)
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

func TestShareLinksFollowAnUpdateAndAreDroppedWhenAReleaseHasNone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.installer(fakeRelease(t, "1", withShare("1"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.installer(fakeRelease(t, "2", withShare("2"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(f.home, "share", "centurion", "plugin.json"))
	if err != nil || !strings.Contains(string(body), "plugin-2") {
		t.Fatalf("%q %v", body, err)
	}
	if _, err := f.installer(fakeRelease(t, "3", standard("3"), nil)).Install(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.home, "share", "centurion")); err == nil {
		t.Fatal("share/centurion outlived the release that shipped it")
	}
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
		})
	}
}

func TestFailureAfterTheSwitchPutsTheShareLinksBack(t *testing.T) {
	afterSwitchFails := func(t *testing.T) {
		old := afterSwitch
		afterSwitch = func() error { return errors.New("disk full") }
		t.Cleanup(func() { afterSwitch = old })
	}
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
		after := f.snapshot(t)
		if after != before || !strings.Contains(after, "share/centurion -> ../current/centurion/share/centurion") {
			t.Fatalf("not put back:\n%s\nwas:\n%s", after, before)
		}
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

func TestUninstallRemovesTheShareLinksAndOnlyThose(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	in := f.installer(fakeRelease(t, "1", withShare("1"), nil))
	if _, err := in.Install(ctx); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(f.home, "share", "mine")
	os.WriteFile(mine, []byte("x"), 0o644)
	if err := in.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.home, "share", "centurion")); err == nil {
		t.Error("share/centurion was left")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("a file that was not ours was removed: %v", err)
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
