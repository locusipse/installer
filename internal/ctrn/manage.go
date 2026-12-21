package ctrn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

type status struct {
	PID       int               `json:"pid"`
	Uptime    int64             `json:"uptime_ms"`
	Remaining *int64            `json:"retires_in_ms"`
	Reason    string            `json:"reason"`
	Mode      string            `json:"mode"`
	Holds     []json.RawMessage `json:"holds"`
}

func socketPath(dir string, port int) string {
	// macOS allows 103 pathname bytes plus the terminating NUL. Keep
	// existing paths for running sessions and shorten only unusable ones.
	name := filepath.Join(dir, "control", strconv.Itoa(port)+".sock")
	if len(name) > 103 {
		return filepath.Join(dir, "c", strconv.Itoa(port))
	}
	return name
}

// Use only ctrn's private control socket. A stale session file or reused PID
// is never sufficient authority to send a signal.
func request(path string, pid int, stop bool) (status, error) {
	var s status
	info, err := os.Lstat(path)
	if err != nil {
		return s, err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return s, errors.New("unexpected control file")
	}
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return s, err
	}
	defer c.Close()
	cmd := "status"
	timeout := 3 * time.Second
	if stop {
		cmd = "stop " + strconv.Itoa(pid)
		timeout = 10 * time.Second
	}
	_ = c.SetDeadline(time.Now().Add(timeout))
	if _, err = fmt.Fprintln(c, cmd); err != nil {
		return s, err
	}
	if err = json.NewDecoder(io.LimitReader(c, 4096)).Decode(&s); err != nil {
		return s, err
	}
	if s.PID != pid || s.Remaining == nil {
		return s, errors.New("control identity or status mismatch")
	}
	if stop {
		_ = c.Close()
		// The socket acknowledges HTTP shutdown before the process finishes
		// flushing logs and closing remaining resources.
		deadline := time.Now().Add(5 * time.Second)
		for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			if time.Now().After(deadline) {
				return s, errors.New("shutdown acknowledged but process is still exiting")
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	return s, nil
}

func daemonCLI(bin string, command ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	args := []string{"--daemon", "join", "--json"}
	if db := os.Getenv("EXPLORER_CENTURION_DATABASE"); db != "" {
		args = append(args, "--database", db)
	}
	args = append(args, command...)
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil, fmt.Errorf("%s: %w %s", strings.Join(command, " "), err, exit.Stderr)
	}
	return out, err
}

func daemonStatus(bin string) (status, error) {
	b, err := daemonCLI(bin, "serve", "status")
	if err != nil {
		return status{}, err
	}
	var d struct {
		Served *bool
		Daemon status
	}
	if json.Unmarshal(b, &d) != nil || d.Served == nil || (*d.Served && d.Daemon.PID <= 0) {
		return status{}, errors.New("unrecognized daemon status")
	}
	if !*d.Served {
		return status{}, nil
	}
	return d.Daemon, nil
}

func (s status) safe() bool {
	return s.Mode == "on_demand" && s.Reason == "within_cooldown" && s.Holds != nil && len(s.Holds) == 0 && s.Remaining != nil && *s.Remaining > 0
}

// A daemon may be idle with durable workflows waiting for user input.
// Only stop queries unfinished runs. Never perform this read in ps.
func protect(bin string, d status) error {
	if !d.safe() {
		return fmt.Errorf("daemon %d protected (%s), wait for idle or use --force to interrupt work", d.PID, d.Reason)
	}
	out, err := daemonCLI(bin, "run", "list")
	if err != nil {
		return err
	}
	var runs []struct{ ID, Status string }
	if json.Unmarshal(out, &runs) != nil || runs == nil {
		return errors.New("cannot confirm whether workflows are active")
	}
	if len(runs) > 0 {
		return fmt.Errorf("%d unfinished workflow(s), including %s (%s). Use --force to stop anyway", len(runs), runs[0].ID, runs[0].Status)
	}
	return nil
}

func (s status) row(w io.Writer, name, port string) {
	if s.PID == 0 {
		return
	}
	state := s.Reason
	if s.Remaining != nil && (state == "" || state == "within_cooldown") {
		switch ms := *s.Remaining; ms {
		case -1:
			state = "active"
		case -2:
			state = "no timeout"
		default:
			state = "idle, exits in " + (time.Duration(ms) * time.Millisecond).Round(time.Second).String()
		}
	}
	fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\n", name, s.PID, port, time.Duration(s.Uptime/1000)*time.Second, state)
}

type target struct {
	port int
	session
}

func sessions(dir, which string) ([]target, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []target
	for _, e := range entries {
		port, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil || port <= 0 || port > 65535 || e.Name() != strconv.Itoa(port)+".json" || !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var s session
		if len(b) == 0 {
			continue
		}
		if json.Unmarshal(b, &s) != nil || s.PID <= 1 || (s.Name != "Forma" && s.Name != "Centurion") {
			return nil, fmt.Errorf("invalid session %s", e.Name())
		}
		if which != "--all" && which != "explorer" && !strings.EqualFold(which, s.Name) {
			continue
		}
		if errors.Is(syscall.Kill(s.PID, 0), syscall.ESRCH) {
			continue
		}
		result = append(result, target{port, s})
	}
	return result, nil
}

func manage(dir, bin, op string, args []string) error {
	stop := op == "stop"
	which := "--all"
	force := false
	if stop {
		if len(args) == 2 && args[1] == "--force" {
			force = true
			args = args[:1]
		}
		if len(args) != 1 {
			return errors.New("specify --all, explorer, centurion or forma")
		}
		which = args[0]
		switch which {
		case "--all", "centurion":
		case "explorer", "forma":
			if force {
				return errors.New("--force only applies to the daemon")
			}
		default:
			return errors.New("unknown stop target")
		}
	} else if len(args) != 0 {
		return errors.New("usage: ctrn ps")
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	defer w.Flush()
	if !stop {
		fmt.Fprintln(w, "SERVICE\tPID\tPORT\tUPTIME\tSTATE")
	}
	targets, err := sessions(dir, which)
	if err != nil {
		return err
	}
	var d status
	var failures []error
	if which == "--all" || which == "centurion" {
		d, err = daemonStatus(bin)
		if err != nil {
			if stop {
				return err
			}
			failures = append(failures, err)
		}
		if stop && d.PID != 0 && !force {
			if err := protect(bin, d); err != nil {
				return fmt.Errorf("nothing stopped: %w", err)
			}
		}
		if !stop {
			d.row(w, "Centurion daemon", "-")
		}
	}
	for _, t := range targets {
		name := t.Name + " Explorer"
		s, err := request(socketPath(dir, t.port), t.PID, stop)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
				if errors.Is(syscall.Kill(t.PID, 0), syscall.ESRCH) {
					continue
				}
				if !stop {
					fmt.Fprintf(w, "%s\t%d\t%d\t-\tunverified, no control socket (older build or shutting down)\n", name, t.PID, t.port)
					continue
				}
				err = errors.New("no control socket, let the previous server exit before relaunching")
			}
			failures = append(failures, fmt.Errorf("%s pid %d port %d: %w", name, t.PID, t.port, err))
			continue
		}
		if stop {
			fmt.Fprintf(w, "Stopped %s (pid %d)\n", name, t.PID)
		} else {
			s.row(w, name, strconv.Itoa(t.port))
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	if stop && d.PID != 0 {
		// Explorer shutdown may take time. Check the current daemon again just
		// before requesting retirement, including for replacement under --force.
		if !force && len(targets) > 0 {
			if err := protect(bin, d); err != nil {
				return err
			}
		}
		current, err := daemonStatus(bin)
		if err != nil {
			return err
		}
		if current.PID == 0 {
			return nil
		}
		if current.PID != d.PID || (!force && !current.safe()) {
			return fmt.Errorf("daemon changed or busy (%s), left running", current.Reason)
		}
		if _, err = daemonCLI(bin, "serve", "stop"); err != nil {
			return err
		}
		fmt.Fprintf(w, "Stopped Centurion daemon (pid %d)\n", d.PID)
	}
	if d.PID == 0 && len(targets) == 0 {
		fmt.Fprintln(w, "No matching services running.")
	}
	return nil
}
