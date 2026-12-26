package opencodep

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const (
	jobPrefix  = "arbor-opencode-"
	recordName = "job.json"
	maxCommand = 64 << 20
	listLimit  = "200"
	startSlack = 5 * time.Second
)

type record struct {
	PID     int    `json:"pid"`
	Dir     string `json:"dir"`
	Agent   string `json:"agent"`
	Session string `json:"session,omitempty"`
	Fork    string `json:"fork,omitempty"`
	Copy    string `json:"copy,omitempty"`
	Started int64  `json:"started"`
	Prompt  string `json:"prompt"`

	JobPID     int    `json:"job_pid,omitempty"`
	JobStart   string `json:"job_start,omitempty"`
	JobCommand string `json:"job_command,omitempty"`
}

func promptHash(prompt string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(prompt)))
	return hex.EncodeToString(sum[:])
}

func writeRecord(tmp string, r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	part := filepath.Join(tmp, recordName+".part")
	if err := os.WriteFile(part, data, 0o600); err != nil {
		return err
	}
	return os.Rename(part, filepath.Join(tmp, recordName))
}

func readRecord(tmp string) (record, bool) {
	var r record
	if !ownedPrivate(tmp, true) || !ownedPrivate(filepath.Join(tmp, recordName), false) {
		return r, false
	}
	data, err := os.ReadFile(filepath.Join(tmp, recordName))
	if err != nil || json.Unmarshal(data, &r) != nil {
		return r, false
	}
	switch {
	case r.PID <= 0 || !filepath.IsAbs(r.Dir) || !strings.HasPrefix(r.Agent, "arbor-"):
		return r, false
	case r.Session != "" && !sessionForm.MatchString(r.Session):
		return r, false
	case r.Fork != "" && !sessionForm.MatchString(r.Fork):
		return r, false
	case r.Copy != "" && !sessionForm.MatchString(r.Copy):
		return r, false
	case r.JobPID < 0:
		return r, false
	}
	return r, true
}

func ownedPrivate(path string, dir bool) bool {
	info, err := os.Lstat(path)
	if err != nil || info.IsDir() != dir || !(dir || info.Mode().IsRegular()) {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid() && info.Mode().Perm()&0o077 == 0
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func CleanLeftovers(ctx context.Context, root, binary string) {
	if root == "" {
		root = os.TempDir()
	}
	if binary == "" {
		binary = "opencode"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	c := cleaner{binary: binary, timeout: defaultDelete}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if !strings.HasPrefix(e.Name(), jobPrefix) {
			continue
		}
		tmp := filepath.Join(root, e.Name())
		r, ok := readRecord(tmp)
		if !ok || r.PID == os.Getpid() || alive(r.PID) {
			continue
		}
		env, err := environ(os.Environ(), jobConfig(r.Agent, ""), filepath.Join(tmp, "opencode.json"))
		if err != nil {
			continue
		}
		if c.clean(ctx, r, env) {
			_ = os.RemoveAll(tmp)
		}
	}
}

const (
	stopWait = 3 * time.Second
	killWait = 2 * time.Second
)

func procInfo(pid int) (start, command string, err error) {
	ps := func(args ...string) (string, error) {
		cmd := exec.Command("ps", args...)
		cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	p := strconv.Itoa(pid)
	if start, err = ps("-o", "lstart=", "-p", p); err != nil || start == "" {
		return "", "", errors.New("ps did not name the process")
	}
	if command, err = ps("-ww", "-o", "args=", "-p", p); err != nil || command == "" {
		return "", "", errors.New("ps did not name the process")
	}
	return start, command, nil
}

func agentRunning(agent string) bool {
	out, err := exec.Command("ps", "-ax", "-ww", "-o", "args=").Output()
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line+" ", " --agent "+agent+" ") {
			return true
		}
	}
	return false
}

func jobGone(r record) bool {
	if r.JobPID == 0 {
		return !agentRunning(r.Agent)
	}
	if !alive(r.JobPID) {
		return true
	}
	start, command, err := procInfo(r.JobPID)
	switch {
	case err != nil:
		return !alive(r.JobPID)
	case r.JobStart == "":
		return false
	case start != r.JobStart:
		return true
	case command != r.JobCommand:
		return false
	}
	return stopGroupOf(r.JobPID)
}

func stopGroupOf(pid int) bool {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	if groupGone(pid, stopWait) {
		return true
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	return groupGone(pid, killWait)
}

func groupGone(pgid int, limit time.Duration) bool {
	for deadline := time.Now().Add(limit); ; time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(-pgid, 0) != nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

type cleaner struct {
	binary  string
	timeout time.Duration
}

func (c cleaner) clean(ctx context.Context, r record, env []string) bool {
	if !jobGone(r) {
		return false
	}
	dir := r.Dir
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		dir = ""
	}
	ids := []string{}
	switch {
	case r.Session != "":
		ids = append(ids, r.Session)
	case r.Copy != "":
		ids = append(ids, r.Copy)
	case r.Fork != "" && dir != "":
		found, ok := c.findCopies(ctx, r, env)
		if !ok {
			return false
		}
		ids = found
	}
	if dir == "" {
		dir = os.TempDir()
	}
	done := true
	for _, id := range ids {
		if id == r.Fork {
			continue
		}
		done = c.delete(ctx, dir, env, id) && done
	}
	return done
}

func (c cleaner) delete(ctx context.Context, dir string, env []string, id string) bool {
	out, errText, err := c.command(ctx, dir, env, "session", "delete", id, "--standalone")
	return err == nil || strings.Contains(string(out)+errText, "Session not found")
}

type listed struct {
	ID      string `json:"id"`
	Created int64  `json:"created"`
}

type exported struct {
	Info struct {
		Fork struct {
			SessionID string `json:"sessionID"`
		} `json:"fork"`
		Time struct {
			Archived int64 `json:"archived"`
		} `json:"time"`
	} `json:"info"`
	Messages []struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		Agent string `json:"agent"`
	} `json:"messages"`
}

func (c cleaner) findCopies(ctx context.Context, r record, env []string) ([]string, bool) {
	out, _, err := c.command(ctx, r.Dir, env, "session", "list", "--standalone", "--format", "json", "-n", listLimit)
	if err != nil {
		return nil, false
	}
	var sessions []listed
	if json.Unmarshal(out, &sessions) != nil {
		return nil, false
	}
	from := r.Started - startSlack.Milliseconds()
	var ids []string
	for _, s := range sessions {
		if s.Created < from || s.ID == r.Fork || !sessionForm.MatchString(s.ID) {
			continue
		}
		data, _, err := c.command(ctx, r.Dir, env, "session", "export", s.ID, "--standalone")
		if err != nil {
			return nil, false
		}
		var ex exported
		if json.Unmarshal(data, &ex) == nil && isOurCopy(ex, r) {
			ids = append(ids, s.ID)
		}
	}
	return ids, true
}

func isOurCopy(ex exported, r record) bool {
	if ex.Info.Fork.SessionID != r.Fork || ex.Info.Time.Archived == 0 {
		return false
	}
	ours := -1
	for i, m := range ex.Messages {
		if m.Type == "user" && promptHash(m.Text) == r.Prompt {
			ours = i
		}
	}
	if ours < 0 {
		return false
	}
	for _, m := range ex.Messages[ours+1:] {
		if m.Type == "assistant" && m.Agent != r.Agent {
			return false
		}
	}
	return true
}

func (c cleaner) command(ctx context.Context, dir string, env []string, args ...string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.binary, args...)
	cmd.Dir, cmd.Env = dir, env
	procgroup.Own(cmd)
	cmd.Cancel = func() error { procgroup.Kill(cmd); return nil }
	cmd.WaitDelay = time.Second
	out := &limitBuffer{max: maxCommand}
	stderr := &procgroup.TailBuffer{Max: stderrKeep}
	cmd.Stdout, cmd.Stderr = out, stderr
	end, err := procgroup.Start(cmd)
	if err != nil {
		return nil, "", err
	}
	err = cmd.Wait()
	end()
	if out.over {
		return nil, "", errors.New("OpenCode wrote more than Arbor reads")
	}
	return out.buf.Bytes(), stderr.LastLines(5), err
}

type limitBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (b *limitBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		b.over = true
		return len(p), nil
	}
	return b.buf.Write(p)
}
