package ctrn

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProtect(t *testing.T) {
	ms := int64(10000)
	d := status{PID: 234, Mode: "on_demand", Reason: "within_cooldown", Remaining: &ms, Holds: []json.RawMessage{}}
	for _, reason := range []string{"", "armed_timer", "active_work", "request_in_flight", "held", "long_running", "retiring", "unknown"} {
		busy := d
		busy.Reason = reason
		if busy.safe() {
			t.Fatal(reason)
		}
	}
	held := d
	held.Holds = []json.RawMessage{[]byte("{}")}
	if held.safe() {
		t.Fatal("hold ignored")
	}
	bin := filepath.Join(t.TempDir(), "centurion")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$RUNS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, runs := range []string{"null", "broken", `[{"id":"test","status":"waiting_user"}]`, "[]"} {
		t.Setenv("RUNS", runs)
		if (protect(bin, d) == nil) != (runs == "[]") {
			t.Fatal(runs)
		}
	}
}

func TestManageCommands(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "centurion")
	log := filepath.Join(dir, "calls")
	t.Setenv("LOG", log)
	t.Setenv("EXPLORER_CENTURION_DATABASE", "")
	script := `#!/bin/sh
echo "$*" >> "$LOG"
case "$*" in
 "--daemon join --json serve status") echo '{"served":true,"daemon":{"pid":237,"mode":"on_demand","reason":"within_cooldown","holds":[],"retires_in_ms":20000}}';;
 "--daemon join --json run list") echo "$RUNS";;
 "--daemon join --json serve stop") echo '{"stopped":true}';;
 *) exit 2;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := manage(dir, bin, "ps", nil); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	if string(calls) != "--daemon join --json serve status\n" {
		t.Fatal(string(calls))
	}
	t.Setenv("RUNS", `[{"id":"waiting"}]`)
	for _, args := range [][]string{nil, {"--force"}, {"other"}, {"forma", "--force"}, {"--all"}, {"centurion"}} {
		if manage(dir, bin, "stop", args) == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	calls, _ = os.ReadFile(log)
	if strings.Contains(string(calls), "serve stop") {
		t.Fatal(string(calls))
	}
	for _, args := range [][]string{{"centurion", "--force"}, {"--all"}} {
		if err := manage(dir, bin, "stop", args); err != nil {
			t.Fatal(err)
		}
		t.Setenv("RUNS", "[]")
	}
	calls, _ = os.ReadFile(log)
	if strings.Count(string(calls), "serve stop") != 2 {
		t.Fatal(string(calls))
	}
}

func TestForwardCLI(t *testing.T) {
	if os.Getenv("CTRN_FORWARD_TEST") != "" {
		if err := run("ctrn", []string{os.Getenv("CTRN_FORWARD_TEST"), "run", "list", "a b"}); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	t.Setenv("CENTURION_HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "centurion"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\nexit 17\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CTRN_FORMA_BIN", "")
	if err := os.Link(filepath.Join(dir, "bin", "centurion"), filepath.Join(dir, "bin", "forma")); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"centurion", "cli", "centurion-cli", "forma"} {
		t.Setenv("CTRN_FORWARD_TEST", prefix)
		cmd := exec.Command(os.Args[0], "-test.run=^TestForwardCLI$")
		out, err := cmd.Output()
		if err == nil || cmd.ProcessState.ExitCode() != 17 || string(out) != "run\nlist\na b\n" {
			t.Fatalf("%q %v", out, err)
		}
	}
}

func TestSessionWithoutControlCannotStopAnotherProcess(t *testing.T) {
	dir := t.TempDir()
	b, err := json.Marshal(session{Name: "Forma", PID: os.Getpid()})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "7457.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = manage(dir, "", "stop", []string{"forma"}); err == nil || !strings.Contains(err.Error(), "no control socket") {
		t.Fatalf("unverified stop: %v", err)
	}
	if err = manage(dir, "", "stop", []string{"explorer"}); err == nil {
		t.Fatal("unverified explorer stopped")
	}
}

func TestDaemonReplacementRefused(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "centurion")
	t.Setenv("TRACK", filepath.Join(dir, "state"))
	script := `#!/bin/sh
case "$*" in
 *"serve status")
 pid=123
 if test -f "$TRACK"; then pid=456; fi
 touch "$TRACK"
 echo '{"served":true,"daemon":{"pid":'$pid'}}';;
 *) echo "unexpected stop" > "$TRACK";exit 1;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	err := manage(dir, bin, "stop", []string{"--all", "--force"})
	if err == nil || !strings.Contains(err.Error(), "daemon changed") {
		t.Fatalf("unexpected result %v", err)
	}
}

func TestControlPathLength(t *testing.T) {
	dir := "/" + strings.Repeat("a", 92)
	if got := socketPath(dir, 17461); len(got) > 103 || got != filepath.Join(dir, "c", "17461") {
		t.Fatal(got)
	}
	if got := socketPath("/short", 17461); got != "/short/control/17461.sock" {
		t.Fatal(got)
	}
}
