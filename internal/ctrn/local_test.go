package ctrn

import (
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestLocalInstall(t *testing.T) {
	user := t.TempDir()
	home := filepath.Join(user, ".centurion")
	src := filepath.Join(user, "source")
	for _, name := range []string{"bin/centurion", "bin/centuriond", "bin/centurion-update"} {
		fixture(t, filepath.Join(home, name), "release")
	}
	fixture(t, nodePath(home), "runtime")
	for _, name := range []string{"ctrn", "forma", "package.json", "src/style.css", "dist/server.js", "dist/server-idle.js", "dist/prototype.html"} {
		fixture(t, filepath.Join(src, name), "first")
	}
	fixture(t, filepath.Join(src, "package-lock.json"), `{"packages":{"":{},"node_modules/react":{"version":"1"},"node_modules/dev":{"dev":true}}}`)
	meta := filepath.Join(src, "node_modules/react/package.json")
	fixture(t, meta, `{"version":"1"}`)
	self := filepath.Join(src, "ctrn")
	install := func() error {
		return installLocal(user, home, self, []string{"--forma", filepath.Join(src, "forma"), "--explorer", src})
	}
	public := filepath.Join(user, ".local/bin/ctrn")
	active := filepath.Join(home, "tools/current")
	check := func(want string) {
		t.Helper()
		for _, p := range []string{public, filepath.Join(active, "ctrn")} {
			info, err := os.Lstat(p)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0700 {
				t.Fatalf("expected private regular executable at %s: %v", p, err)
			}
			if got, err := os.ReadFile(p); err != nil || string(got) != want {
				t.Fatalf("%s: %s, %v", p, got, err)
			}
		}
	}
	if err := install(); err != nil {
		t.Fatal(err)
	}
	check("first")
	if files, err := os.ReadDir(filepath.Dir(public)); err != nil || len(files) != 1 {
		t.Fatalf("public commands: %v %v", files, err)
	}
	fixture(t, self, "second")
	fixture(t, meta, `{"version":"2"}`)
	if install() == nil {
		t.Fatal("accepted mismatched dependencies")
	}
	check("first")
	fixture(t, meta, `{"version":"1"}`)
	if err := install(); err != nil {
		t.Fatal(err)
	}
	check("second")
	fixture(t, public, "unrelated")
	if install() == nil {
		t.Fatal("replaced unrelated command")
	}
}

func TestRegisteredProjects(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	home := filepath.Join(root, "home")
	first := filepath.Join(root, "one [project]")
	second := filepath.Join(root, "second")
	for _, p := range []string{first, second} {
		fixture(t, filepath.Join(p, "graph/PROD-1/node.json"), "{}")
	}
	for _, args := range [][]string{{"add", "game", filepath.Join(first, "graph")}, {"default", "game"}, {"list"}} {
		if err := projects(home, args); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"add", "game", second}, {"default", "unknown"}, {"add", "bad", home}} {
		if projects(home, args) == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	expect := func(name, path, want string) {
		t.Helper()
		got, err := selectProject(home, name, path, "")
		if got != want || (err != nil) != (want == "") {
			t.Fatalf("selection %q %q returned %q, %v", name, path, got, err)
		}
	}
	expect("", "", first)
	expect("", second, second)
	expect("game", second, "")
	expect("missing", "", "")
	t.Chdir(second)
	expect("", "", second)
	expect("game", "", first)
	if err = os.Rename(first, first+".moved"); err != nil {
		t.Fatal(err)
	}
	expect("game", "", "")
	if err = projects(home, []string{"remove", "game"}); err != nil {
		t.Fatal(err)
	}
	if !hasGraph(first + ".moved") {
		t.Fatal("unregister deleted project")
	}
	t.Chdir(root)
	expect("", "", "")
}
