package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (e *reqEnv) sendAs(env map[string]string, args ...string) (int, string, string) {
	ops := e.sendOps("")
	var asked []string
	tmux := ops.Tmux
	ops.Tmux = func(a ...string) (string, error) {
		asked = append(asked, strings.Join(a, " "))
		return tmux(a...)
	}
	ops.Getenv = func(k string) string { return env[k] }
	var out, errOut bytes.Buffer
	code := runSend(args, strings.NewReader(""), &out, &errOut, ops)
	if len(asked) != 0 {
		errOut.WriteString(" (asked tmux: " + strings.Join(asked, "; ") + ")")
	}
	return code, out.String(), errOut.String()
}

func TestSendFromACodexAgentWithAMailFolderLeavesTheMessageThereWithoutAskingTmux(t *testing.T) {
	e := sendEnv(t)
	dir := filepath.Join(e.ws.MailDropRoot(), "cx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := e.sendAs(map[string]string{tmuxdesk.MailAgentEnv: "cx", tmuxdesk.MailDirEnv: dir}, "boss", "the", "tests", "pass")
	if code != 0 || !strings.Contains(out, "Left for Arbor to put in boss's mailbox") || errOut != "" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	files, _, err := e.ws.MailDrops(map[string]bool{"cx": true}, nil, 10)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %+v err %v", files, err)
	}
	d, err := workspace.TakeMailDrop(files[0].Path)
	if err != nil || d.To != "boss" || d.Project != e.project.ID || d.Text != "the tests pass" {
		t.Errorf("drop %+v err %v", d, err)
	}
	if _, mail, _ := e.ws.LoadHeldMail(); len(mail) != 0 {
		t.Errorf("mail posted straight away: %+v", mail)
	}
}

func TestSendFromAMailFolderRefusals(t *testing.T) {
	e := sendEnv(t)
	root := e.ws.MailDropRoot()
	for _, c := range []struct {
		env  map[string]string
		args []string
		want string
	}{
		{map[string]string{tmuxdesk.MailAgentEnv: "cx", tmuxdesk.MailDirEnv: filepath.Join(root, "boss")}, []string{"boss", "hi"}, "does not match its name"},
		{map[string]string{tmuxdesk.MailAgentEnv: "cx", tmuxdesk.MailDirEnv: filepath.Join(t.TempDir(), "cx")}, []string{"boss", "hi"}, "does not match its name"},
		{map[string]string{tmuxdesk.MailDirEnv: filepath.Join(root, "cx")}, []string{"boss", "hi"}, "does not match its name"},
		{map[string]string{tmuxdesk.MailAgentEnv: "cx", tmuxdesk.MailDirEnv: filepath.Join(root, "cx")}, []string{"boss", "hi"}, "can't write to your mail folder"},
		{map[string]string{tmuxdesk.MailAgentEnv: "stranger", tmuxdesk.MailDirEnv: filepath.Join(root, "stranger")}, []string{"boss", "hi"}, "stranger is not an agent in one of Arbor's projects"},
		{map[string]string{tmuxdesk.MailAgentEnv: "cx", tmuxdesk.MailDirEnv: filepath.Join(root, "cx")}, []string{"boss", strings.Repeat("a", 10001)}, "the message is too long by"},
	} {
		code, out, errOut := e.sendAs(c.env, c.args...)
		if code != 1 || out != "" || !strings.Contains(errOut, c.want) || strings.Contains(errOut, "asked tmux") {
			t.Errorf("%v: code %d out %q err %q, want %q", c.env, code, out, errOut, c.want)
		}
	}
}
