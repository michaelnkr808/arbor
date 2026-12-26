package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	daemonCommand     = "daemon"
	backgroundCommand = "--background-session"
)

type job struct {
	entry
	Transcript string `json:"transcript"`
	Queued     bool   `json:"queued"`
}

func jobPath(state, id string) string { return filepath.Join(state, "background", id+".json") }

func jobs(state string) []job {
	files, _ := filepath.Glob(filepath.Join(state, "background", "*.json"))
	var out []job
	for _, f := range files {
		var j job
		if data, err := os.ReadFile(f); err == nil && json.Unmarshal(data, &j) == nil {
			out = append(out, j)
		}
	}
	return out
}

func saveJob(state string, j job) {
	b, _ := json.Marshal(j)
	_ = os.MkdirAll(filepath.Dir(jobPath(state, j.ID)), 0o755)
	writeAtomic(jobPath(state, j.ID), b)
}

func listedJobs(state string) []entry {
	var out []entry
	for _, j := range jobs(state) {
		if !alive(j.PID) {
			j.PID, j.Status = 0, ""
			if j.State != "stopped" && j.State != "blocked" {
				j.State = "done"
			}
		}
		out = append(out, j.entry)
	}
	return out
}

func parkedPath(state string, pid int) string {
	return filepath.Join(state, "parked", strconv.Itoa(pid))
}

func parkedOff(state string, pid int) bool {
	_, err := os.Stat(parkedPath(state, pid))
	_, both := os.Stat(filepath.Join(state, "parked-listed"))
	return err == nil && both != nil
}

func runningJob(state, conversation string) (job, bool) {
	for _, j := range jobs(state) {
		if j.SessionID == conversation && alive(j.PID) {
			return j, true
		}
	}
	return job{}, false
}

func stopJob(state, id string) int {
	if _, err := os.Stat(filepath.Join(state, "stop-refuses")); err == nil {
		fmt.Fprintln(os.Stderr, "the background service did not answer")
		return 1
	}
	for _, j := range jobs(state) {
		if j.ID != id {
			continue
		}
		if !alive(j.PID) {
			fmt.Fprintln(os.Stderr, "session "+id+" has already exited")
			return 1
		}
		_ = syscall.Kill(j.PID, syscall.SIGTERM)
		j.State = "stopped"
		saveJob(state, j)
		fmt.Println("stopped " + id)
		return 0
	}
	fmt.Fprintln(os.Stderr, "no session "+id)
	return 1
}

func daemonPath(state string) string { return filepath.Join(state, "daemon.pid") }

func daemonRuns(state string) bool {
	data, _ := os.ReadFile(daemonPath(state))
	pid, _ := strconv.Atoi(string(data))
	return alive(pid)
}

func daemon(state string) int {
	signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	starter := os.Getppid()
	exe, err := os.Executable()
	if err != nil || os.WriteFile(daemonPath(state), []byte(strconv.Itoa(os.Getpid())), 0o644) != nil {
		return 1
	}
	for {
		serves := false
		for _, j := range jobs(state) {
			if j.Queued {
				j.Queued = false
				saveJob(state, j)
				cmd := exec.Command(exe, backgroundCommand, j.ID)
				cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
				if cmd.Start() != nil {
					return 1
				}
				go func() { _ = cmd.Wait() }()
				serves = true
			}
			serves = serves || alive(j.PID)
		}
		if _, err := os.Stat(state); err != nil || !serves && !alive(starter) {
			return 0
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func backgroundSession(home, state, id string) int {
	signal.Ignore(syscall.SIGHUP)
	end := make(chan os.Signal, 1)
	signal.Notify(end, syscall.SIGTERM, syscall.SIGINT)
	data, err := os.ReadFile(jobPath(state, id))
	var j job
	if err != nil || json.Unmarshal(data, &j) != nil {
		return 1
	}
	j.PID = os.Getpid()
	saveJob(state, j)
	card := filepath.Join(claudeDir(home), "sessions", strconv.Itoa(j.PID)+".json")
	for {
		data, err := os.ReadFile(jobPath(state, id))
		if err != nil {
			return 0
		}
		if json.Unmarshal(data, &j) == nil {
			b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": j.SessionID, "cwd": j.Cwd, "procStart": procStart(),
				"status": j.Status, "kind": "bg", "jobId": id, "name": j.Name, "nameSource": "user", "startedAt": j.StartedAt})
			writeAtomic(card, b)
		}
		select {
		case <-end:
			time.Sleep(300 * time.Millisecond)
			_ = os.Remove(card)
			return 0
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func appendLine(path string, line map[string]any) {
	b, _ := json.Marshal(line)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func (a *agent) park() {
	old, next := a.sessionID, uuid()
	id := next[:8]
	_ = os.MkdirAll(filepath.Dir(a.transcript(next)), 0o755)
	was, _ := os.ReadFile(a.transcript(old))
	appendLine(a.transcript(next), map[string]any{"type": "derived-from", "sessionId": next, "sessions": []map[string]string{{"id": old, "via": "fork"}}})
	for _, l := range strings.Split(string(was), "\n") {
		var line map[string]any
		if json.Unmarshal([]byte(l), &line) == nil && line["type"] != "derived-from" {
			line["sessionId"] = next
			appendLine(a.transcript(next), line)
		}
	}
	appendLine(a.transcript(old), map[string]any{"type": "continued-in", "sessionId": old, "continuedInSessionId": next, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)})
	saveJob(a.state, job{entry: entry{ID: id, SessionID: next, Name: a.name, Cwd: a.cwd, Kind: "background", StartedAt: time.Now().UnixMilli(), Status: "idle", State: "done"}, Transcript: a.transcript(next), Queued: true})
	if !daemonRuns(a.state) {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		cmd := exec.Command(exe, daemonCommand, "run")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if cmd.Start() != nil {
			return
		}
		go func() { _ = cmd.Wait() }()
	}
	for i := 0; i < 100; i++ {
		if _, ok := runningJob(a.state, next); ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = os.MkdirAll(filepath.Join(a.state, "parked"), 0o755)
	_ = os.WriteFile(parkedPath(a.state, os.Getpid()), []byte(id), 0o644)
	a.parked, a.mode = id, modeAgents
	a.before = old
	a.sessionID = next
	title("claude agents")
}

func (a *agent) attach() {
	a.mode, a.input, a.shown, a.sent = modeIdle, "", "", ""
	title("✳ " + a.name)
}

func (a *agent) bringBack() {
	if _, err := os.Stat(filepath.Join(a.state, "copy-stays")); err != nil {
		_ = stopJob(a.state, a.parked)
	}
	if _, err := os.Stat(filepath.Join(a.state, "parked-id-stays")); err == nil {
		a.wasParked = a.parked
	}
	_ = os.Remove(parkedPath(a.state, os.Getpid()))
	a.sessionID, a.parked = a.before, ""
	a.attach()
}

func (a *agent) tellJob(e entry) {
	state := e.State
	if state == "idle" {
		state = "done"
		if a.asked {
			state = "blocked"
		}
	}
	for _, j := range jobs(a.state) {
		if j.ID == a.parked && j.State != "stopped" {
			j.Status, j.State, j.WaitingFor = e.Status, state, e.WaitingFor
			saveJob(a.state, j)
		}
	}
}

func title(words string) { fmt.Print("\x1b]2;" + words + "\x07") }

func (a *agent) agentsScreen(cols int) []string {
	return []string{" 1 agent", "", " ❯ " + a.name + "  done", "", rule(cols, ""), "❯ " + a.shown, rule(cols, ""), "  describe a task for a new session · enter to open · esc to go back"}
}
