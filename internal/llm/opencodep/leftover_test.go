package opencodep

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
)

func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func leftJob(t *testing.T, root, name string, r record) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(dir, r); err != nil {
		t.Fatal(err)
	}
	return dir
}

func standInBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(bin, []byte(standIn), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCODE_CONFIG", "")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	return bin
}

func seenCopy(root string) bool {
	left, _ := os.ReadDir(root)
	for _, e := range left {
		if r, ok := readRecord(filepath.Join(root, e.Name())); ok && r.Copy != "" {
			return true
		}
	}
	return false
}

func gone(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

func TestALeftoverJobOfAnArborThatDiedIsDeletedAtTheNextStart(t *testing.T) {
	fakeDir, root, work := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("FAKE_DIR", fakeDir)
	bin := standInBin(t)
	dead := leftJob(t, root, jobPrefix+"1", record{PID: deadPID(t), Dir: work, Agent: "arbor-0011", Session: "ses_arborleft1", Started: 1, Prompt: promptHash("x")})
	copied := leftJob(t, root, jobPrefix+"2", record{PID: deadPID(t), Dir: work, Agent: "arbor-0022", Fork: "ses_parent1", Copy: "ses_copy2", Started: 1, Prompt: promptHash("x")})
	living := leftJob(t, root, jobPrefix+"3", record{PID: os.Getppid(), Dir: work, Agent: "arbor-0033", Session: "ses_arborlive3", Started: 1, Prompt: promptHash("x")})
	CleanLeftovers(context.Background(), root, bin)
	deletes, _ := os.ReadFile(filepath.Join(fakeDir, "deletes"))
	got := strings.Split(strings.TrimSpace(string(deletes)), "\n")
	slices.Sort(got)
	if !slices.Equal(got, []string{"session delete ses_arborleft1 --standalone", "session delete ses_copy2 --standalone"}) {
		t.Errorf("deletes %q", got)
	}
	if !gone(dead) || !gone(copied) || gone(living) {
		t.Errorf("folders left: dead %v, copied %v, a running Arbor's kept %v", !gone(dead), !gone(copied), !gone(living))
	}
}

func TestOnlyFoldersArborMadeAreTouched(t *testing.T) {
	fakeDir, root, work := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("FAKE_DIR", fakeDir)
	bin := standInBin(t)
	r := record{PID: deadPID(t), Dir: work, Agent: "arbor-0044", Session: "ses_arborleft4", Started: 1, Prompt: promptHash("x")}
	other := leftJob(t, root, "someone-else-1", r)
	open := leftJob(t, root, jobPrefix+"open", r)
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := r
	bad.Session = "--auto"
	flag := leftJob(t, root, jobPrefix+"flag", bad)
	plain := filepath.Join(root, jobPrefix+"plain")
	if err := os.Mkdir(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	CleanLeftovers(context.Background(), root, bin)
	if data, _ := os.ReadFile(filepath.Join(fakeDir, "deletes")); len(data) != 0 {
		t.Errorf("deleted %q", data)
	}
	for _, dir := range []string{other, open, flag, plain} {
		if gone(dir) {
			t.Errorf("%s was removed", filepath.Base(dir))
		}
	}
}

func exportJSON(parent string, archived int64, msgs ...map[string]string) string {
	data, _ := json.Marshal(map[string]any{
		"info":     map[string]any{"fork": map[string]string{"sessionID": parent}, "time": map[string]int64{"archived": archived}},
		"messages": msgs,
	})
	return string(data)
}

func TestAForkWhoseCopyWasNeverSeenIsFoundByArborsOwnMarks(t *testing.T) {
	fakeDir, root, work, exports := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("FAKE_DIR", fakeDir)
	t.Setenv("FAKE_EXPORTS", exports)
	bin := standInBin(t)
	started := time.Now().Add(-time.Minute).UnixMilli()
	prompt := "Summarize your branch"
	r := record{PID: deadPID(t), Dir: work, Agent: "arbor-0055", Fork: "ses_parent5", Started: started, Prompt: promptHash(prompt)}
	dir := leftJob(t, root, jobPrefix+"5", r)
	user := map[string]string{"type": "user", "text": prompt + "\n"}
	files := map[string]string{
		"ses_ours":       exportJSON("ses_parent5", 1, map[string]string{"type": "user", "text": "earlier"}, map[string]string{"type": "assistant", "agent": "build"}, user, map[string]string{"type": "assistant", "agent": "arbor-0055"}),
		"ses_oursearly":  exportJSON("ses_parent5", 1, user),
		"ses_yours":      exportJSON("ses_parent5", 1, map[string]string{"type": "user", "text": "my own question"}),
		"ses_notarchive": exportJSON("ses_parent5", 0, user),
		"ses_otherjob":   exportJSON("ses_parent5", 1, user, map[string]string{"type": "assistant", "agent": "arbor-9999"}),
		"ses_otherfork":  exportJSON("ses_parent6", 1, user),
	}
	list := []map[string]any{{"id": "ses_parent5", "created": started + 10}, {"id": "ses_old", "created": started - time.Hour.Milliseconds()}}
	for id, body := range files {
		if err := os.WriteFile(filepath.Join(exports, id+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		list = append(list, map[string]any{"id": id, "created": started + 100})
	}
	listFile := filepath.Join(t.TempDir(), "list.json")
	data, _ := json.Marshal(list)
	if err := os.WriteFile(listFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_LIST", listFile)
	CleanLeftovers(context.Background(), root, bin)
	deletes, _ := os.ReadFile(filepath.Join(fakeDir, "deletes"))
	got := strings.Split(strings.TrimSpace(string(deletes)), "\n")
	slices.Sort(got)
	if !slices.Equal(got, []string{"session delete ses_ours --standalone", "session delete ses_oursearly --standalone"}) {
		t.Errorf("deletes %q", got)
	}
	exported, _ := os.ReadFile(filepath.Join(fakeDir, "exports"))
	if strings.Contains(string(exported), "ses_old") || strings.Contains(string(exported), "ses_parent5") {
		t.Errorf("read sessions from before the job or the agent's own: %q", exported)
	}
	if !gone(dir) {
		t.Error("the job's folder is kept")
	}
}

func TestQuittingDuringAJobLeavesARecordTheNextStartCleansUp(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "opencode")
	script := "#!/bin/sh\nif [ \"$1\" = session ]; then echo \"$*\" >> \"$FAKE_DIR/deletes\"; exit 0; fi\necho '{\"type\":\"step_start\",\"sessionID\":\"ses_copy7\",\"part\":{}}'\ntouch \"$FAKE_DIR/started\"\nexec sleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("OPENCODE_CONFIG", "")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	p, err := New(bin, "")
	if err != nil {
		t.Fatal(err)
	}
	p.grace, p.tmpRoot = 50*time.Millisecond, t.TempDir()
	req := llm.Request{Conversation: llm.FromHistory([]llm.Turn{{Role: "user", Text: "Summarize"}}), ForkFrom: "ses_parent7", Dir: t.TempDir()}
	ch := p.Stream(context.Background(), req)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if seenCopy(p.tmpRoot) {
			break
		}
	}
	procgroup.StopAll()
	collect(t, ch)
	procgroup.ReopenForTest()
	if data, _ := os.ReadFile(filepath.Join(dir, "deletes")); len(data) != 0 {
		t.Fatalf("deleted while quitting %q", data)
	}
	left, _ := os.ReadDir(p.tmpRoot)
	if len(left) != 1 {
		t.Fatalf("%d folders left", len(left))
	}
	job := filepath.Join(p.tmpRoot, left[0].Name())
	r, ok := readRecord(job)
	if !ok || r.Copy != "ses_copy7" || r.Fork != "ses_parent7" || r.PID != os.Getpid() {
		t.Fatalf("record %+v %v", r, ok)
	}
	r.PID = deadPID(t)
	if err := writeRecord(job, r); err != nil {
		t.Fatal(err)
	}
	CleanLeftovers(context.Background(), p.tmpRoot, bin)
	data, _ := os.ReadFile(filepath.Join(dir, "deletes"))
	if strings.TrimSpace(string(data)) != "session delete ses_copy7 --standalone" {
		t.Errorf("deletes %q", data)
	}
	if !gone(job) {
		t.Error("the record is kept after the clean-up")
	}
}
