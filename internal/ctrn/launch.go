package ctrn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

type app struct {
	name    string
	port    int
	project string
	cmd     *exec.Cmd
	banner  string
}
type session struct {
	Name, Project string
	PID           int
}

func (a app) launch(dir string, noOpen bool) error {
	if a.port < 1 || a.port > 65535 {
		return fmt.Errorf("invalid port %d", a.port)
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(a.port))
	url := "http://" + addr + "/"
	if err := a.ensure(dir, addr, url); err != nil {
		return err
	}
	fmt.Println(url)
	if noOpen {
		return nil
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if msg, err := exec.CommandContext(ctx, opener, url).CombinedOutput(); err != nil {
		return fmt.Errorf("open %s manually (%w) %s", url, err, bytes.TrimSpace(msg))
	}
	return nil
}

// Serialize competing launches on one port. Never open an unknown listener
// or silently switch a Forma session to a different project.
func (a app) ensure(dir, addr, url string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, strconv.Itoa(a.port)+".json")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	var old session
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		conn.Close()
		if json.NewDecoder(f).Decode(&old) != nil || old.Name != a.name || old.Project != a.project || old.PID <= 0 || errors.Is(syscall.Kill(old.PID, 0), syscall.ESRCH) {
			return fmt.Errorf("%s is in use by another server or project; choose --port", addr)
		}
		return ready(url)
	}
	control := socketPath(dir, a.port)
	if len(control) > 103 {
		return errors.New("control socket path too long, use a shorter CENTURION_HOME")
	}
	if err := os.MkdirAll(filepath.Dir(control), 0700); err != nil {
		return err
	}
	info, err := os.Lstat(filepath.Dir(control))
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("ctrn control directory must be private")
	}
	if err := os.Remove(control); err != nil && !os.IsNotExist(err) {
		return err
	}
	a.cmd.Env = append(a.cmd.Environ(), "CTRN_CONTROL="+control)
	log, err := os.CreateTemp(dir, "startup-")
	if err != nil {
		return err
	}
	defer log.Close()
	defer os.Remove(log.Name())
	a.cmd.Stdout = log
	a.cmd.Stderr = log
	a.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = a.cmd.Start(); err != nil {
		return err
	}
	finished := make(chan error, 1)
	go func() { finished <- a.cmd.Wait() }()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-deadline.C:
			_ = a.cmd.Process.Kill()
			return fmt.Errorf("timeout waiting for %s", url)
		case err := <-finished:
			msg, _ := io.ReadAll(io.NewSectionReader(log, 0, 4096))
			return fmt.Errorf("server exited during startup (%v) %s", err, bytes.TrimSpace(msg))
		case <-poll.C:
			var buf [4096]byte
			n, _ := log.ReadAt(buf[:], 0)
			if !bytes.Contains(buf[:n], []byte(a.banner+url)) {
				continue
			}
			if err := f.Truncate(0); err == nil {
				err = json.NewEncoder(f).Encode(session{a.name, a.project, a.cmd.Process.Pid})
				if err == nil {
					return ready(url)
				}
			}
			_ = a.cmd.Process.Kill()
			return errors.New("could not save local server identity")
		}
	}
}
func ready(url string) error {
	c := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %s", url, res.Status)
	}
	return nil
}
