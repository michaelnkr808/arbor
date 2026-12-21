package machines

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func TestAStartRequestNeedsNoPaneAndCarriesOnlyItsPick(t *testing.T) {
	good := []ActRequest{
		{Version: ActVersion, Act: ActChoices, ID: "head:p1"},
		{Version: ActVersion, Act: ActChoices, ID: "claude:a", Pane: "%7"},
		{Version: ActVersion, Act: ActStart, ID: "head:p1", Program: "codex", Model: "gpt-5", Effort: "high"},
		{Version: ActVersion, Act: ActStart, ID: "head:p1"},
	}
	for _, req := range good {
		var b bytes.Buffer
		if err := EncodeRequest(&b, req); err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		got, err := DecodeRequest(b.Bytes())
		if err != nil || got != req {
			t.Fatalf("%+v came back as %+v (%v)", req, got, err)
		}
	}
	bad := []ActRequest{
		{Version: ActVersion, Act: ActChoices, ID: "head:p1", Program: "codex"},
		{Version: ActVersion, Act: ActChoices, ID: "head:p1", Effort: "high"},
		{Version: ActVersion, Act: ActStart, ID: "head:p1", Text: "hello"},
		{Version: ActVersion, Act: ActStart, ID: "head:p1", Choice: 1},
		{Version: ActVersion, Act: ActStart, ID: "head:p1", Model: "a" + string(rune(0x1b)) + "b"},
		{Version: ActVersion, Act: ActStart, ID: "", Program: "codex"},
		{Version: ActVersion, Act: ActStart, ID: "head:p1", Pane: "12"},
		{Version: ActVersion, Act: ActReply, ID: "claude:a", Pane: "%7", Text: "hi", Program: "codex"},
		{Version: ActVersion, Act: ActClose, ID: "claude:a", Pane: ""},
		{Version: ActVersion, Act: ActClose, ID: "claude:a", Pane: "%7", Model: "opus"},
	}
	for _, req := range bad {
		var b bytes.Buffer
		if err := EncodeRequest(&b, req); err == nil {
			t.Errorf("%+v was taken", req)
		}
	}
}

func sampleChoices() *ActStartChoices {
	return &ActStartChoices{Project: "arbor", Where: "new worktree", Opening: "", Programs: []ActProgram{
		{Word: "", Name: "Claude Code", Model: "sonnet", Effort: "high",
			Models:  []ActLine{{Name: "sonnet", Value: "sonnet"}, {Name: "default", Detail: "Claude Code's own"}, {Name: "other…", Other: true}},
			Efforts: map[string][]ActLine{"sonnet": {{Name: "default", Value: ""}, {Name: "high", Value: "high"}}, "": {{Name: "default"}}},
			Other:   []ActLine{{Name: "default"}}},
		{Word: "codex", Name: "Codex", Refusal: "Codex is not installed"},
	}}
}

func TestAnAnswerCarriesWhatCanStartThere(t *testing.T) {
	var b bytes.Buffer
	if err := EncodeResult(&b, ActResult{Done: true, Said: "what can start in arbor", Start: sampleChoices()}); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeResult(b.Bytes())
	if err != nil || got.Start == nil || len(got.Start.Programs) != 2 || got.Start.Programs[0].Efforts["sonnet"][1].Value != "high" || got.Start.Programs[1].Refusal == "" {
		t.Fatalf("came back as %+v (%v)", got.Start, err)
	}
}

func TestTooMuchToStartIsCutOnTheWayOutAndRefusedOnTheWayIn(t *testing.T) {
	c := sampleChoices()
	for i := 0; i < MaxActPrograms+4; i++ {
		c.Programs = append(c.Programs, ActProgram{Word: "p" + strconv.Itoa(i), Name: "P"})
	}
	for i := 0; i < MaxActModels+10; i++ {
		c.Programs[0].Models = append(c.Programs[0].Models, ActLine{Name: "m", Value: "m" + strconv.Itoa(i)})
	}
	c.Programs[0].Efforts["not-listed"] = []ActLine{{Name: "x"}}
	var b bytes.Buffer
	if err := EncodeResult(&b, ActResult{Done: true, Said: "x", Start: c}); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeResult(b.Bytes())
	if err != nil || len(got.Start.Programs) != MaxActPrograms || len(got.Start.Programs[0].Models) != MaxActModels {
		t.Fatalf("%v", err)
	}
	if _, ok := got.Start.Programs[0].Efforts["not-listed"]; ok {
		t.Fatal("levels of a model the list does not name went out")
	}
	esc := string(rune(0x5c)) + "u001b"
	line := strings.Replace(b.String(), `"project":"arbor"`, `"project":"ar`+esc+`bor"`, 1)
	if _, err := DecodeResult([]byte(line)); err == nil {
		t.Fatal("a control character in the project was taken")
	}
	many := sampleChoices()
	for i := 0; i < MaxActPrograms; i++ {
		many.Programs = append(many.Programs, ActProgram{Name: "P"})
	}
	if err := many.check(); err == nil {
		t.Fatal("too many programs were taken")
	}
}

func TestAnOlderFarSideIsKnownByHowItRefusesAStart(t *testing.T) {
	heading := ActRequest{Act: ActChoices, ID: "head:p1"}
	row := ActRequest{Act: ActChoices, ID: "claude:a", Pane: "%7"}
	cases := []struct {
		req   ActRequest
		res   ActResult
		older bool
	}{
		{row, ActResult{Said: `could not read the request: "choices" is not an action`}, true},
		{heading, ActResult{Said: `could not read the request: the pane "" is not a tmux pane id`}, true},
		{row, ActResult{Said: `could not read the request: the pane "" is not a tmux pane id`}, false},
		{ActRequest{Act: ActStart, ID: "claude:a", Pane: "%7"}, ActResult{Said: `could not read the request: "start" is not an action`}, true},
		{row, ActResult{Done: true, Said: `could not read the request: "choices" is not an action`}, false},
		{row, ActResult{Said: "no Arbor is running there"}, false},
	}
	for _, c := range cases {
		if got := OlderFarSide(c.req, c.res); got != c.older {
			t.Errorf("%+v / %q: older %v", c.req, c.res.Said, got)
		}
	}
}
