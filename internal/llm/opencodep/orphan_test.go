package opencodep

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const sleeper = `#!/bin/sh
if [ "$1" = "session" ]; then
  echo "$*" >> "$FAKE_DIR/deletes"
  exit 0
fi
touch "$FAKE_DIR/started"
sleep 30 &
wait
`

type orphan struct {
	pid   int
	start string
	cmd   string
	done  chan struct{}
}

func startOrphan(t *testing.T, bin, agent string) *orphan {
	t.Helper()
	cmd := exec.Command(bin, "run", "--standalone", "--format", "json", "--agent", agent, "--session", "ses_arborlive9", "--archived")
	procgroup.Own(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	o := &orphan{pid: cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(o.done)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-o.pid, syscall.SIGKILL)
		<-o.done
	})
	started := filepath.Join(os.Getenv("FAKE_DIR"), "started")
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
	}
	var err error
	if o.start, o.cmd, err = procInfo(o.pid); err != nil {
		t.Fatal(err)
	}
	return o
}

func (o *orphan) running() bool {
	select {
	case <-o.done:
		return false
	default:
		return true
	}
}

func orphanRig(t *testing.T) (fakeDir, root, bin string) {
	t.Helper()
	fakeDir, root = t.TempDir(), t.TempDir()
	t.Setenv("FAKE_DIR", fakeDir)
	t.Setenv("OPENCODE_CONFIG", "")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	bin = filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(bin, []byte(sleeper), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeDir, root, bin
}

func deletesOf(fakeDir string) string {
	data, _ := os.ReadFile(filepath.Join(fakeDir, "deletes"))
	return strings.TrimSpace(string(data))
}

func TestAJobStillRunningAfterArborDiedIsStoppedBeforeItsSessionIsDeleted(t *testing.T) {
	fakeDir, root, bin := orphanRig(t)
	o := startOrphan(t, bin, "arbor-00a1")
	dir := leftJob(t, root, jobPrefix+"a1", record{PID: deadPID(t), Dir: t.TempDir(), Agent: "arbor-00a1", Session: "ses_arborlive9", Started: 1, Prompt: promptHash("x"), JobPID: o.pid, JobStart: o.start, JobCommand: o.cmd})
	CleanLeftovers(context.Background(), root, bin)
	select {
	case <-o.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the job's process still runs")
	}
	if syscall.Kill(-o.pid, 0) == nil {
		t.Error("something in the job's process group still runs")
	}
	if got := deletesOf(fakeDir); got != "session delete ses_arborlive9 --standalone" {
		t.Errorf("deletes %q", got)
	}
	if !gone(dir) {
		t.Error("the record is kept")
	}
}

func TestALiveProcessWithTheJobsPidAndStartButAnotherCommandIsLeftAndItsSessionKept(t *testing.T) {
	fakeDir, root, bin := orphanRig(t)
	o := startOrphan(t, bin, "arbor-00a2")
	dir := leftJob(t, root, jobPrefix+"a2", record{PID: deadPID(t), Dir: t.TempDir(), Agent: "arbor-00a2", Session: "ses_arborlive9", Started: 1, Prompt: promptHash("x"), JobPID: o.pid, JobStart: o.start, JobCommand: "opencode run --agent arbor-other"})
	CleanLeftovers(context.Background(), root, bin)
	time.Sleep(200 * time.Millisecond)
	if !o.running() {
		t.Error("a process Arbor can't prove is its job was stopped")
	}
	if got := deletesOf(fakeDir); got != "" {
		t.Errorf("deleted %q while the process may be the job", got)
	}
	if gone(dir) {
		t.Error("the record is gone; the next start could not try again")
	}
}

func TestAPidTakenByAnotherProcessIsLeftAloneAndTheSessionDeleted(t *testing.T) {
	fakeDir, root, bin := orphanRig(t)
	o := startOrphan(t, bin, "arbor-00a3")
	dir := leftJob(t, root, jobPrefix+"a3", record{PID: deadPID(t), Dir: t.TempDir(), Agent: "arbor-00a4", Session: "ses_arborold3", Started: 1, Prompt: promptHash("x"), JobPID: o.pid, JobStart: "Mon Jan  1 00:00:00 2001", JobCommand: o.cmd})
	CleanLeftovers(context.Background(), root, bin)
	time.Sleep(200 * time.Millisecond)
	if !o.running() {
		t.Error("a process that only shares the job's old pid was stopped")
	}
	if got := deletesOf(fakeDir); got != "session delete ses_arborold3 --standalone" {
		t.Errorf("deletes %q", got)
	}
	if !gone(dir) {
		t.Error("the record is kept")
	}
}

func TestAJobWhosePidWasNeverWrittenDownIsLeftWhileItsAgentStillRuns(t *testing.T) {
	fakeDir, root, bin := orphanRig(t)
	o := startOrphan(t, bin, "arbor-00a5")
	dir := leftJob(t, root, jobPrefix+"a5", record{PID: deadPID(t), Dir: t.TempDir(), Agent: "arbor-00a5", Session: "ses_arborlive9", Started: 1, Prompt: promptHash("x")})
	CleanLeftovers(context.Background(), root, bin)
	if !o.running() || deletesOf(fakeDir) != "" || gone(dir) {
		t.Errorf("running %v, deletes %q, record kept %v", o.running(), deletesOf(fakeDir), !gone(dir))
	}
}

func TestAJobWritesDownItsProcessWhenItStarts(t *testing.T) {
	fakeDir, _, bin := orphanRig(t)
	p, err := New(bin, "")
	if err != nil {
		t.Fatal(err)
	}
	p.grace, p.tmpRoot = 50*time.Millisecond, t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	ch := p.Stream(ctx, one("x"))
	var r record
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		left, _ := os.ReadDir(p.tmpRoot)
		if len(left) == 1 {
			if got, ok := readRecord(filepath.Join(p.tmpRoot, left[0].Name())); ok && got.JobCommand != "" {
				r = got
				break
			}
		}
	}
	start, command, err := procInfo(r.JobPID)
	if err != nil || start != r.JobStart || command != r.JobCommand || !strings.Contains(command, "--agent "+r.Agent) {
		t.Errorf("record %+v, ps %q %q %v", r, start, command, err)
	}
	cancel()
	collect(t, ch)
	_ = fakeDir
}
