package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (e *reqEnv) saveAgents(t *testing.T, projectID string, agents ...string) {
	t.Helper()
	nodes := []string{`"root":{"id":"root","type":"root","title":"root","status":"idle"}`}
	for i, a := range agents {
		id := "n" + string(rune('a'+i))
		nodes = append(nodes, `"`+id+`":`+strings.Replace(a, "{", `{"id":"`+id+`","parent_id":"root",`, 1))
	}
	text := `{"root_id":"root","active_node_id":"root","nodes":{` + strings.Join(nodes, ",") + `}}`
	if err := os.MkdirAll(filepath.Dir(e.ws.SessionPath(projectID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.ws.SessionPath(projectID), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func agentRecord(name, runtime string, extra string) string {
	return `{"type":"agent_link","title":"x","status":"idle","agent_runtime":"` + runtime + `","tmux_session":"` + name + `"` + extra + `}`
}

func sendEnv(t *testing.T) *reqEnv {
	t.Helper()
	e := newReqEnv(t)
	e.saveAgents(t, e.project.ID,
		agentRecord("boss", tree.RuntimeClaude, ""),
		agentRecord("cx", tree.RuntimeCodex, ""),
		agentRecord("gone", tree.RuntimeCodex, `,"ended_by_you":true`),
		agentRecord("asleep", tree.RuntimeCodex, ""),
	)
	e.now = time.Now()
	e.paneOf["%3"] = "cx"
	e.sessions["cx"] = true
	return e
}

var sendPanes = map[string]string{"boss": "%1", "cx": "%3", "far": "%9"}

func (e *reqEnv) sendOps(pane string) requestOps {
	ops := e.ops(pane)
	tmux := ops.Tmux
	ops.Tmux = func(args ...string) (string, error) {
		if len(args) == 5 && args[0] == "display-message" && strings.HasPrefix(args[3], "=") && strings.HasSuffix(args[3], ":") {
			name := strings.TrimSuffix(strings.TrimPrefix(args[3], "="), ":")
			if !e.sessions[name] {
				return "", errors.New("no session")
			}
			return sendPanes[name] + "\t4242\n", nil
		}
		return tmux(args...)
	}
	return ops
}

func (e *reqEnv) send(pane string, stdin string, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := runSend(args, strings.NewReader(stdin), &out, &errOut, e.sendOps(pane))
	return code, out.String(), errOut.String()
}

func TestSendLeavesOneMessageInTheMailboxOfAnAgentInTheSameProject(t *testing.T) {
	e := sendEnv(t)
	code, out, errOut := e.send("%1", "", "cx", "please", "run", "the", "tests")
	if code != 0 || !strings.Contains(out, "Sent to cx's mailbox") || !strings.Contains(out, "arbor send boss") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	_, mail, problem := e.ws.LoadHeldMail()
	if problem != "" || len(mail) != 1 {
		t.Fatalf("mail %+v problem %q", mail, problem)
	}
	if m := mail[0]; m.From != "boss" || m.To != "cx" || m.Project != e.project.ID || m.Text != "please run the tests" || m.Pane != "%3" || m.PanePID != 4242 {
		t.Errorf("mail %+v", m)
	}
	if code, _, errOut := e.send("%3", "the tests pass\n", "boss", "-"); code != 0 {
		t.Fatalf("answer from Codex: %q", errOut)
	}
	if _, mail, _ := e.ws.LoadHeldMail(); len(mail) != 2 || mail[1].From != "cx" || mail[1].To != "boss" || mail[1].Text != "the tests pass" {
		t.Errorf("mail %+v", mail)
	}
}

func TestSendRefusals(t *testing.T) {
	e := sendEnv(t)
	other, err := e.ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.saveAgents(t, other.ID, agentRecord("far", tree.RuntimeCodex, ""))
	e.sessions["far"] = true
	for _, c := range []struct {
		pane string
		args []string
		want string
		code int
	}{
		{"%1", []string{"cx"}, "usage: arbor send", 2},
		{"%1", []string{"cx", "  "}, "usage: arbor send", 2},
		{"%1", []string{"no such", "hi"}, "usage: arbor send", 2},
		{"", []string{"cx", "hi"}, "TMUX_PANE is not set", 1},
		{"%2", []string{"cx", "hi"}, "someone is not an agent in one of Arbor's projects", 1},
		{"%1", []string{"boss", "hi"}, "that is your own name", 1},
		{"%1", []string{"far", "hi"}, "far is not an agent arbor send reaches in web; the ones it reaches are: asleep, cx", 1},
		{"%1", []string{"gone", "hi"}, "gone is not an agent arbor send reaches", 1},
		{"%1", []string{"asleep", "hi"}, "asleep is not running now", 1},
		{"%1", []string{"cx", strings.Repeat("a", tmuxdesk.MaxReplyRunes)}, "the message is too long by", 1},
	} {
		code, out, errOut := e.send(c.pane, "", c.args...)
		if code != c.code || out != "" || !strings.Contains(errOut, c.want) {
			t.Errorf("%s %q: code %d out %q err %q, want %q", c.pane, c.args, code, out, errOut, c.want)
		}
	}
	if _, mail, _ := e.ws.LoadHeldMail(); len(mail) != 0 {
		t.Errorf("refused sends left mail: %+v", mail)
	}
}

func TestSendRefusesMoreThanTheMailboxHolds(t *testing.T) {
	e := sendEnv(t)
	for i := 0; i < workspace.MaxMailPerAgent; i++ {
		if code, _, errOut := e.send("%1", "", "cx", "hi"); code != 0 {
			t.Fatalf("send %d: %q", i, errOut)
		}
	}
	if code, _, errOut := e.send("%1", "", "cx", "one more"); code != 1 || !strings.Contains(errOut, "messages already wait in cx's mailbox") {
		t.Errorf("code %d err %q", code, errOut)
	}
}
