package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestProjectResolution(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "with spaces")
	node := filepath.Join(project, "graph", "PROD-test")
	if err := os.MkdirAll(node, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(node, "node.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(node)
	for _, in := range []string{"", project, filepath.Join(project, "graph")} {
		got, err := selectProject(base, "", in, base)
		want, _ := filepath.EvalSymlinks(project)
		if err != nil || got != want {
			t.Fatalf("selection %q = %q, %v", in, got, err)
		}
	}
	t.Chdir(base)
	got, err := selectProject(base, "", "", project)
	want, _ := filepath.EvalSymlinks(project)
	if err != nil || got != want {
		t.Fatalf("default = %q, %v", got, err)
	}
}

func TestRefuseUnrelatedListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a := app{name: "Forma", port: ln.Addr().(*net.TCPAddr).Port}
	if err := a.launch(t.TempDir(), true); err == nil {
		t.Fatal("opened a different server")
	}
}

func TestCheckCannotDisableReadOnlyMode(t *testing.T) {
	for _, arg := range []string{"--check=false", "-check=0", "--check=F"} {
		if err := run("ctrn", []string{"check", arg}); err == nil {
			t.Fatalf("accepted %q", arg)
		}
	}
}

func TestExplorerProcess(t *testing.T) {
	if os.Getenv("CTRN_TEST_LISTENER") == "" {
		return
	}
	server := &http.Server{Addr: os.Getenv("CTRN_TEST_LISTENER"), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "page") }), ReadHeaderTimeout: time.Second}
	ln, err := net.Listen("tcp", server.Addr)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("Test at http://%s/\n", ln.Addr())
	time.AfterFunc(10*time.Second, func() { _ = server.Close() })
	_ = server.Serve(ln)
}

func TestLaunchOpensOnlyReadySessions(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	out := filepath.Join(dir, "opened")
	t.Setenv("CTRN_TEST_OPEN", out)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(dir, opener), []byte("#!/bin/sh\necho \"$1\" >> \"$CTRN_TEST_OPEN\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExplorerProcess$")
	cmd.Env = append(os.Environ(), "CTRN_TEST_LISTENER="+addr)
	a := app{"Test", port, "project", cmd, "Test at "}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()
	if err := a.launch(dir, false); err != nil {
		t.Fatal(err)
	}
	a.cmd = nil
	if err := a.launch(dir, true); err != nil {
		t.Fatal(err)
	}
	if err := a.launch(dir, false); err != nil {
		t.Fatal(err)
	}
	a.project = "other"
	if err := a.launch(dir, false); err == nil {
		t.Fatal("wrong project opened")
	}
	got, err := os.ReadFile(out)
	want := "http://" + addr + "/\n"
	if err != nil || string(got) != want+want {
		t.Fatalf("got %q, err %v", got, err)
	}
}
