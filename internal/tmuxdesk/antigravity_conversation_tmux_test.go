package tmuxdesk

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/codexcli"
)

const agyStandIn = `package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func tmux(args ...string) {
	_ = exec.Command(os.Getenv("STANDIN_TMUX"), append([]string{"-L", os.Getenv("STANDIN_SOCKET")}, args...)...).Run()
}

func main() {
	args := os.Args[1:]
	f, err := os.OpenFile(os.Getenv("STANDIN_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.WriteString(strings.Join(args, " ") + "\n")
		_ = f.Close()
	}
	id := os.Getenv("STANDIN_NEW_ID")
	for i, a := range args {
		if a == "--conversation" && i+1 < len(args) {
			id = args[i+1]
		}
	}
	os.Stdout.WriteString("? for shortcuts                       Gemini 4 Hydrogen\n")
	name := os.Getenv("STANDIN_NAME")
	tmux("wait-for", "-S", "ready-"+name)
	tmux("wait-for", "go-"+name)
	agy := os.Getenv("STANDIN_AGY")
	list := filepath.Join(agy, "cache", "last_conversations.json")
	byFolder := map[string]string{}
	if data, err := os.ReadFile(list); err == nil {
		_ = json.Unmarshal(data, &byFolder)
	}
	cwd, _ := os.Getwd()
	byFolder[cwd] = id
	data, _ := json.MarshalIndent(byFolder, "", "  ")
	_ = os.MkdirAll(filepath.Dir(list), 0o755)
	_ = os.WriteFile(list, data, 0o600)
	_ = os.MkdirAll(filepath.Join(agy, "conversations"), 0o755)
	db := filepath.Join(agy, "conversations", id+".db")
	_ = os.WriteFile(db, []byte("x"), 0o600)
	held, _ := os.Open(db)
	tmux("wait-for", "-S", "written-"+name)
	time.Sleep(time.Minute)
	_ = held.Close()
}
`

func TestAnAntigravityAgentLearnsOnlyItsOwnConversationAndIsRestoredInIt(t *testing.T) {
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-agytest-%d", rand.Intn(1_000_000))
	tmux := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, tmuxPath, append([]string{"-L", socket}, args...)...)
		c.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
		out, err := c.CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() { _, _ = tmux("kill-server") })
	bin, src := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(agyStandIn), 0o644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "antigravity"), filepath.Join(src, "main.go"))
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in antigravity: %v %s", err, out)
	}
	agy := filepath.Join(t.TempDir(), ".gemini", "antigravity-cli")
	logs := t.TempDir()
	const first = "6f1f0d7e-1d2c-4b3a-8a9b-0c1d2e3f4a5b"
	const byHand = "0b7e2f4c-5d6e-4f70-8192-a3b4c5d6e7f8"
	wrapper := func(name, id string) string {
		return "#!/bin/sh\nSTANDIN_TMUX='" + tmuxPath + "' STANDIN_SOCKET='" + socket + "' STANDIN_AGY='" + agy + "' STANDIN_LOG='" + filepath.Join(logs, name) +
			"' STANDIN_NEW_ID='" + id + "' STANDIN_NAME=" + name + " exec '" + filepath.Join(bin, "antigravity") + "' \"$@\"\n"
	}
	hand := filepath.Join(t.TempDir(), "agy")
	for path, body := range map[string]string{filepath.Join(bin, "agy"): wrapper("ag", first), hand: wrapper("hand", byHand)} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	if out, err := tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep", "120"); err != nil {
		t.Fatalf("starting the server: %v %s", err, out)
	}
	signal := func(what string) {
		t.Helper()
		if out, err := tmux("wait-for", what); err != nil {
			t.Fatalf("no %s: %v %s", what, err, out)
		}
	}
	turn := func(name string) {
		t.Helper()
		_, _ = tmux("wait-for", "-S", "go-"+name)
		signal("written-" + name)
	}

	work := t.TempDir()
	const earlier = "75028604-f1ac-417d-aaac-d8545d3e6d62"
	old := time.Now().Add(-2 * time.Hour)
	for path, body := range map[string]string{
		filepath.Join(agy, "cache", "last_conversations.json"): `{"` + work + `": "` + earlier + `"}`,
		filepath.Join(agy, "conversations", earlier+".db"):     "x",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	d := New()
	d.Socket, d.TmuxBin = socket, tmuxPath
	d.Getenv = func(string) string { return "" }
	d.Timeout, d.StartTimeout = 10*time.Second, 10*time.Second
	const model = "gemini-4-hydrogen-low"
	if _, err := d.Start(context.Background(), StartOptions{Program: "agy", Name: "ag", Dir: work, Model: model}); err != nil {
		t.Fatal(err)
	}
	signal("ready-ag")
	var began time.Time
	_, _, basic, err := d.AllAgentPanes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range basic {
		if p.Session == "ag" && p.Program == "agy" {
			began = p.Created
		}
	}
	if began.IsZero() {
		t.Fatalf("the stand-in's pane is not an Antigravity pane: %+v", basic)
	}
	learn := func() string {
		t.Helper()
		out, err := tmux("display-message", "-p", "-t", "=ag:", "#{pane_pid}")
		if err != nil {
			t.Fatalf("the agent's pane: %v %s", err, out)
		}
		pane, _ := strconv.Atoi(strings.TrimSpace(out))
		procs, err := agycli.Processes(context.Background())
		if err != nil {
			t.Fatalf("listing Antigravity's processes: %v", err)
		}
		return agycli.Learned(agy, work, began, nil, procs, pane)
	}
	if got := learn(); got != "" {
		t.Errorf("learned %q from the entry written before the agent started", got)
	}

	if out, err := tmux("new-session", "-d", "-s", "hand", "-c", work, "--", hand); err != nil {
		t.Fatalf("the hand-run agy: %v %s", err, out)
	}
	signal("ready-hand")
	turn("hand")
	if got := learn(); got != "" {
		t.Errorf("learned %q while a hand-run Antigravity works in the folder", got)
	}
	if out, err := tmux("kill-session", "-t", "=hand"); err != nil {
		t.Fatalf("stopping the hand-run agy: %v %s", err, out)
	}
	if got := learn(); got != "" {
		t.Errorf("learned the hand-run conversation %q after it quit", got)
	}
	turn("ag")
	id := learn()
	if id != first {
		t.Fatalf("learned %q, want the agent's own %s", id, first)
	}

	if out, err := tmux("kill-session", "-t", "=ag"); err != nil {
		t.Fatalf("stopping it: %v %s", err, out)
	}
	if got := agycli.StandingOf(agy, id, work); got != codexcli.Alone {
		t.Fatalf("standing after the stop: %v", got)
	}
	st, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: "agy", Name: "ag", Dir: work, Resume: id, Model: model, SkipPermissions: true}, 0)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if st.Name != "ag" || st.Pane == "" || st.PID <= 1 {
		t.Errorf("restored %+v", st)
	}
	signal("ready-ag")
	turn("ag")
	data, err := os.ReadFile(filepath.Join(logs, "ag"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	want := []string{"--model " + model, "--conversation " + id + " --dangerously-skip-permissions --model " + model}
	if len(lines) != 2 || lines[0] != want[0] || lines[1] != want[1] {
		t.Errorf("the stand-in was started with %q, want %q", lines, want)
	}
	if got := agycli.StandingOf(agy, id, work); got != codexcli.Alone {
		t.Errorf("standing after the restore: %v", got)
	}
	if got := learn(); got != id {
		t.Errorf("after the restore its process holds %q, want %s", got, id)
	}
}
