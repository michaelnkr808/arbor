package scenario

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const leakRecordEnv = "ARBOR_SCENARIO_LEAK_RECORD"

type leakRecord struct {
	Root     string `json:"root"`
	Watchdog int    `json:"watchdog"`
	PIDs     []int  `json:"pids"`
}

func TestNothingOutlivesAKilledTestBinary(t *testing.T) {
	if path := os.Getenv(leakRecordEnv); path != "" {
		holdADeskUntilKilled(t, path)
		return
	}
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(t.TempDir(), "record.json")
	hold, let, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := exec.Command(exe, "-test.run=^TestNothingOutlivesAKilledTestBinary$", "-test.count=1", "-test.timeout=10m")
	cmd.Env = append(os.Environ(), leakRecordEnv+"="+record, binsEnv+"="+bins.Dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = hold, &out, &out
	err = cmd.Start()
	hold.Close()
	if err != nil {
		let.Close()
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	var rec leakRecord
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
		let.Close()
		if rec.Root != "" {
			_, _ = sweep(rec.Root, bins.tmux, 0)
			_ = os.RemoveAll(rec.Root)
		}
	})

	deadline := time.Now().Add(2 * Timeout)
	for {
		if data, err := os.ReadFile(record); err == nil && json.Unmarshal(data, &rec) == nil {
			break
		}
		select {
		case <-exited:
			t.Fatalf("the child test binary ended before it recorded its desk:\n%s", out.String())
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for the child test binary to record its desk", 2*Timeout)
		}
	}
	for _, pid := range rec.PIDs {
		if !running(pid) {
			t.Fatalf("process %d of the child's desk is not running before the kill", pid)
		}
	}

	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-exited
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("the child test binary did not end by the SIGKILL: %v\n%s", cmd.ProcessState, out.String())
	}

	alive := func() []int {
		var left []int
		for _, pid := range rec.PIDs {
			if running(pid) {
				left = append(left, pid)
			}
		}
		return left
	}
	within := Timeout
	deadline = time.Now().Add(within)
	for len(alive()) > 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if left := alive(); len(left) > 0 {
		t.Fatalf("%d of the %d processes of the killed binary's desk still run %s after the kill: %s", len(left), len(rec.PIDs), within, describe(left))
	}
	if _, err := os.Stat(rec.Root); !os.IsNotExist(err) {
		t.Errorf("the killed binary's desk folder %s is still there (%v)", rec.Root, err)
	}
}

func holdADeskUntilKilled(t *testing.T, path string) {
	d := New(t, bins)
	pane := d.StartArbor("main")
	toList(d, pane)
	d.Tmux("new-session", "-d", "-s", "hand", "-c", d.Project, "--", "claude")
	waitRow(d, pane, "hand", "idle")
	agent, _, ok := agentIn(d, "hand")
	if !ok {
		t.Fatalf("no stand-in in session hand\n%s", d.Dump())
	}
	server, err := strconv.Atoi(strings.TrimSpace(d.Tmux("display-message", "-p", "#{pid}")))
	if err != nil {
		t.Fatal(err)
	}
	arbor := 0
	for _, p := range d.Panes() {
		if p.ID == pane {
			arbor = p.PID
		}
	}
	if d.watch == nil {
		t.Fatal("the desk has no watchdog")
	}
	rec := leakRecord{Root: d.Root, Watchdog: d.watch.pid, PIDs: []int{server, arbor, agent.PID, d.watch.pid}}
	for _, pid := range rec.PIDs {
		if pid <= 1 {
			t.Fatalf("the desk's processes %v (tmux server, Arbor, stand-in, watchdog) have one not known", rec.PIDs)
		}
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".new", data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	_, _ = os.Stdin.Read(b[:])
	t.Fatal("the parent test let go of its child before killing it")
}
