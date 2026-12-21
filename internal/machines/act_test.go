package machines

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nastyReply = "it's \"done\"; $(touch /tmp/arbor-act-x) `id` && rm -rf ~ | cat\nline two\tend \\ é"

func goodReply() ActRequest {
	return ActRequest{Version: ActVersion, Act: ActReply, ID: "claude:a", Pane: "%12", Text: nastyReply}
}

func TestActRequestRoundTripKeepsTheTextExactly(t *testing.T) {
	var b bytes.Buffer
	if err := EncodeRequest(&b, goodReply()); err != nil {
		t.Fatal(err)
	}
	line := b.Bytes()
	if bytes.Count(line, []byte("\n")) != 1 || line[len(line)-1] != '\n' {
		t.Fatalf("not one line: %q", line)
	}
	got, err := DecodeRequest(line)
	if err != nil {
		t.Fatal(err)
	}
	if got != goodReply() {
		t.Fatalf("got %+v", got)
	}
	answer := ActRequest{Version: ActVersion, Act: ActAnswer, ID: "codex:c", Pane: "%3", Choice: 2, Block: "Allow?\n1. Yes\n2. No"}
	b.Reset()
	if err := EncodeRequest(&b, answer); err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeRequest(b.Bytes()); err != nil || got != answer {
		t.Fatalf("answer: %+v %v", got, err)
	}
}

func TestActRequestRefusals(t *testing.T) {
	mod := func(f func(r *ActRequest)) ActRequest { r := goodReply(); f(&r); return r }
	cases := map[string]ActRequest{
		"version":      mod(func(r *ActRequest) { r.Version = 2 }),
		"no id":        mod(func(r *ActRequest) { r.ID = "" }),
		"id control":   mod(func(r *ActRequest) { r.ID = "claude:a\x1b[2J" }),
		"pane shell":   mod(func(r *ActRequest) { r.Pane = "%1; rm -rf ~" }),
		"pane target":  mod(func(r *ActRequest) { r.Pane = "alpha:0" }),
		"empty text":   mod(func(r *ActRequest) { r.Text = " \n " }),
		"escape":       mod(func(r *ActRequest) { r.Text = "hi\x1b[201~" }),
		"carriage":     mod(func(r *ActRequest) { r.Text = "hi\r" }),
		"c1":           mod(func(r *ActRequest) { r.Text = "hi\xc2\x9b" }),
		"not utf8":     mod(func(r *ActRequest) { r.Text = "hi\xff" }),
		"long":         mod(func(r *ActRequest) { r.Text = strings.Repeat("a", MaxActText+1) }),
		"reply choice": mod(func(r *ActRequest) { r.Choice = 1 }),
		"unknown":      mod(func(r *ActRequest) { r.Act = "close" }),
		"answer 0":     {Version: ActVersion, Act: ActAnswer, ID: "a", Pane: "%1", Block: "q"},
		"answer 10":    {Version: ActVersion, Act: ActAnswer, ID: "a", Pane: "%1", Choice: 10, Block: "q"},
		"answer blind": {Version: ActVersion, Act: ActAnswer, ID: "a", Pane: "%1", Choice: 1},
		"answer text":  {Version: ActVersion, Act: ActAnswer, ID: "a", Pane: "%1", Choice: 1, Block: "q", Text: "x"},
		"look text":    {Version: ActVersion, Act: ActPrompt, ID: "a", Pane: "%1", Text: "x"},
	}
	for name, r := range cases {
		var b bytes.Buffer
		if err := EncodeRequest(&b, r); err == nil || b.Len() != 0 {
			t.Errorf("%s: encoded (%v)", name, err)
		}
		if name == "not utf8" {
			continue
		}
		raw, _ := jsonLine(r)
		if _, err := DecodeRequest(raw); err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
	for _, line := range []string{"", "x", "[1]", "{\"arbor_act\":1} {}", strings.Repeat(" ", 3)} {
		if _, err := DecodeRequest([]byte(line)); err == nil {
			t.Errorf("%q decoded", line)
		}
	}
	var good bytes.Buffer
	if err := EncodeRequest(&good, goodReply()); err != nil {
		t.Fatal(err)
	}
	for _, tail := range []string{" {}", " x", " 1", "]", " \"more\""} {
		line := strings.TrimRight(good.String(), "\n") + tail
		if _, err := DecodeRequest([]byte(line)); err == nil {
			t.Errorf("a good request with %q after it decoded", tail)
		}
	}
	if _, err := DecodeResult([]byte(`{"arbor_act_answer":1,"done":true,"said":"x"} {"arbor_act_answer":1,"done":false,"said":"y"}`)); err == nil {
		t.Error("two answers on one line decoded")
	}
}

func jsonLine(r ActRequest) ([]byte, error) {
	var b bytes.Buffer
	err := writeLine(&b, r)
	return b.Bytes(), err
}

func TestActResultIsCleanedAndChecked(t *testing.T) {
	var b bytes.Buffer
	err := EncodeResult(&b, ActResult{Said: "sent\x1b[2J to alpha", Above: []string{"Bash\x07 command"}, Options: []ActOption{{Number: 1, Label: "Yes\x1b"}}, Block: "q"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := DecodeResult(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(r.Said+r.Above[0]+r.Options[0].Label, 0x1b) || strings.ContainsRune(r.Above[0], 7) || r.Version != ActVersion {
		t.Fatalf("not cleaned: %+v", r)
	}
	for name, bad := range map[string]string{
		"empty":    `{"arbor_act_answer":1,"done":true,"said":""}`,
		"version":  `{"arbor_act_answer":2,"done":true,"said":"x"}`,
		"control":  "{\"arbor_act_answer\":1,\"done\":true,\"said\":\"x\x1b[2J\"}",
		"option":   `{"arbor_act_answer":1,"done":true,"said":"x","options":[{"number":12,"label":"y"}]}`,
		"a report": `{"arbor_report":1,"host":"h","time":"2026-11-18T09:00:00Z","rows":[]}`,
	} {
		if _, err := DecodeResult([]byte(bad)); err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
}

func TestActArgsCarryNoRequestText(t *testing.T) {
	for _, m := range []Machine{{Name: "studio", Dest: "me@studio.local"}, {Name: "studio", Dest: "studio", Arbor: "/opt/arbor dir/arbor"}} {
		args := ActArgs(m)
		if strings.Join(args[:3], " ") != "-T -o BatchMode=yes" || args[len(args)-2] != m.Dest || args[len(args)-3] != "--" {
			t.Fatalf("%+v: %q", m, args)
		}
		if remote := args[len(args)-1]; remote != RemoteCommand(m, ActWord) || !strings.HasSuffix(remote, " '"+ActWord+"'") {
			t.Fatalf("the remote command is %q", remote)
		}
	}
}

func TestOldArborWordsAreWhatGoFlagsSay(t *testing.T) {
	fs := flag.NewFlagSet("arbor", flag.ContinueOnError)
	var out bytes.Buffer
	fs.SetOutput(&out)
	fs.String("config-dir", "", "")
	if err := fs.Parse([]string{ActWord}); err == nil || !strings.Contains(out.String(), oldArborWords) {
		t.Fatalf("an Arbor without %s says %q (%v)", ActWord, out.String(), err)
	}
}

type actStandin struct {
	ssh, args, stdin string
	env              []string
}

func newActStandin(t *testing.T, body string) actStandin {
	t.Helper()
	dir := t.TempDir()
	s := actStandin{ssh: filepath.Join(dir, "ssh"), args: filepath.Join(dir, "args"), stdin: filepath.Join(dir, "stdin")}
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + s.args + "'; done\ncat > '" + s.stdin + "'\n" + body + "\n"
	if err := os.WriteFile(s.ssh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.env = []string{"PATH=/usr/bin:/bin"}
	return s
}

func (s actStandin) run(t *testing.T, req ActRequest) (ActResult, error) {
	t.Helper()
	return Act(context.Background(), Machine{Name: "studio", Dest: "studio.local"}, req, Config{SSH: s.ssh, Env: s.env})
}

func TestActSendsTheRequestOnStdinAndReadsTheAnswer(t *testing.T) {
	s := newActStandin(t, "echo 'Welcome to studio'\necho '{\"arbor_act_answer\":1,\"done\":true,\"said\":\"sent to alpha\"}'")
	r, err := s.run(t, goodReply())
	if err != nil || !r.Done || r.Said != "sent to alpha" {
		t.Fatalf("%+v %v", r, err)
	}
	in, _ := os.ReadFile(s.stdin)
	got, err := DecodeRequest(in)
	if err != nil || got.Text != nastyReply {
		t.Fatalf("the far side read %q (%v)", in, err)
	}
	args, _ := os.ReadFile(s.args)
	if strings.Contains(string(args), "rm -rf") || strings.Contains(string(args), "touch") || strings.Contains(string(args), "%12") {
		t.Fatalf("the request is on ssh's command line: %q", args)
	}
	if want := strings.Join(ActArgs(Machine{Name: "studio", Dest: "studio.local"}), "\n") + "\n"; string(args) != want {
		t.Fatalf("ssh got %q, want %q", args, want)
	}
}

func TestActFailuresSayWhatHappened(t *testing.T) {
	cases := []struct {
		name, body string
		phase      Phase
		words      string
	}{
		{"old Arbor", "echo 'flag provided but not defined: -act' >&2\necho 'Usage of arbor:' >&2\nexit 2", VersionMismatch, "update Arbor there"},
		{"not installed", "echo 'arbor is not installed' >&2\nexit 127", NotInstalled, "Arbor is not installed on studio.local"},
		{"login", "echo 'me@studio.local: Permission denied (publickey).' >&2\nexit 255", NeedsLogin, "run ssh studio.local once in a terminal"},
		{"unreachable", "echo 'ssh: connect to host studio.local port 22: Connection refused' >&2\nexit 255", Unreachable, "can't reach studio.local: ssh: connect to host studio.local port 22: Connection refused"},
		{"silent", "exit 0", Unreachable, "the other side gave no answer"},
		{"garbage", "echo '{\"arbor_act_answer\":1,\"done\":true}'\nexit 1", Unreachable, "ssh ended with status 1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newActStandin(t, c.body)
			_, err := s.run(t, goodReply())
			var ae *ActError
			if !errors.As(err, &ae) || ae.Phase != c.phase || !strings.Contains(err.Error(), c.words) {
				t.Fatalf("got %v (%+v), want phase %v saying %q", err, ae, c.phase, c.words)
			}
		})
	}
	s := newActStandin(t, "exit 0")
	if _, err := s.run(t, ActRequest{Version: ActVersion, Act: ActReply, ID: "a", Pane: "%1; reboot", Text: "x"}); err == nil {
		t.Fatal("a bad request went out")
	}
	if _, err := os.Stat(s.args); err == nil {
		t.Fatal("ssh ran for a bad request")
	}
}
