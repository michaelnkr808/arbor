package settingsview

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/mcpview"
)

func (e *mcpEnv) paste(text string) {
	e.t.Helper()
	e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	e.settle()
}

func (e *mcpEnv) listFile() string {
	e.t.Helper()
	b, _ := os.ReadFile(e.ws.MCPPath())
	return string(b)
}

func (e *mcpEnv) addBox() string {
	e.t.Helper()
	d := e.s.mcpAddDetail()
	return d.Title + "\n" + d.Explain + "\n" + strings.Join(d.Extra, "\n") + "\n" + d.Problem + "\n" + d.Keys
}

const pastedServer = "{\n  \"mcpServers\": {\n    \"files\": {\n      \"command\": \"files-mcp\",\n      \"args\": [\"--api-key\", \"sekret-arg\"],\n      \"env\": {\"FILES_TOKEN\": \"sekret-env\"}\n    }\n  }\n}\n"

func TestMCPAddKeyFlow(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	before := e.listFile()
	e.paste("dy")
	if e.changes != 0 || e.s.page.mcp.mode != mcpBrowse || e.listFile() != before {
		t.Fatal("a paste on the list ran as keys")
	}
	e.keys("a")
	if !e.s.MCPAddOpen() || !e.s.CapturesKeys() || e.s.CanSearch() {
		t.Fatal("a did not open a box that takes every key")
	}
	e.paste(pastedServer)
	box := e.addBox()
	if strings.Contains(box, "sekret") || !strings.Contains(box, "pasted: 10 lines") {
		t.Fatalf("the box shows what was pasted, or miscounts:\n%s", box)
	}
	if strings.Contains(e.frame, "sekret") {
		t.Fatalf("the frame shows a secret:\n%s", e.frame)
	}
	e.keys("enter")
	if e.question() != "Add files to Arbor's list, saved off? 2 values are hidden above. y/n, or s to see everything first" {
		t.Fatalf("question %q\n%s", e.question(), e.shown())
	}
	for _, text := range []string{e.shown(), e.frame, e.s.List(100, 40)} {
		if strings.Contains(text, "sekret") {
			t.Fatalf("a secret is on screen:\n%s", text)
		}
	}
	if !strings.Contains(e.shown(), "runs: files-mcp") || !strings.Contains(e.shown(), "FILES_TOKEN") {
		t.Fatalf("the question does not say what runs:\n%s", e.shown())
	}
	if e.listFile() != before || e.changes != 0 {
		t.Fatal("something was written before y")
	}
	e.keys("y")
	sv, ok := e.server("files")
	if !ok || mcpview.IsOn(sv.MCPEntry, nil) || sv.All || len(sv.Projects) != 0 || e.changes != 1 {
		t.Fatalf("not saved off: %+v %v %d", sv.MCPEntry, ok, e.changes)
	}
	if got := mcpview.Unmasked(sv.Def); !strings.Contains(strings.Join(got, "\n"), "sekret-env") {
		t.Fatalf("the saved definition lost the value: %v", got)
	}
	if !strings.Contains(e.h.notice, "Added files") || !strings.Contains(e.h.notice, "stays off") || e.s.page.mcp.mode != mcpBrowse {
		t.Fatalf("notice %q", e.h.notice)
	}
	if r, _ := e.s.mcpSelected(); r.kind != mcpRowServer || r.server.Name != "files" {
		t.Fatalf("the cursor is on %q", r.row.Text)
	}
	if strings.Contains(e.h.notice, "sekret") {
		t.Fatal("the notice shows a secret")
	}
}

func TestMCPAddNothingWrittenOnNoOrEsc(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	before := e.listFile()
	for _, no := range []string{"n", "esc", "Y", "enter", " "} {
		e.keys("a")
		e.paste(pastedServer)
		e.keys("enter")
		if e.question() == "" {
			t.Fatalf("no question before %q", no)
		}
		e.keys(no)
		if e.listFile() != before || e.changes != 0 || e.s.page.mcp.mode != mcpBrowse {
			t.Fatalf("%q wrote, or left the question open", no)
		}
	}
	e.keys("a")
	e.paste(pastedServer)
	e.keys("esc")
	if e.listFile() != before || e.changes != 0 || e.s.page.mcp.mode != mcpBrowse || len(e.s.page.mcp.open.typed) != 0 {
		t.Fatal("Esc in the box wrote, or kept the text")
	}
}

func TestMCPAddRefusals(t *testing.T) {
	long := "{\"command\": \"" + strings.Repeat("x", 256<<10) + "\"}"
	cases := []struct {
		name, text, want string
	}{
		{"not json", "this is not a server", "not one JSON object"},
		{"empty", "  \n ", "no server definition"},
		{"a list", "[1, 2]", "not one JSON object"},
		{"two servers", `{"a": {"command": "x"}, "b": {"command": "y"}}`, "defines more than one server"},
		{"no server", `{"mcpServers": {}}`, "no server"},
		{"bad type", `{"x": {"type": "ws", "url": "ws://h"}}`, "can't pass on"},
		{"wrong field type", `{"x": {"command": 5}}`, "can't pass on"},
		{"url on stdio", `{"x": {"command": "c", "url": "https://h"}}`, "can't pass on"},
		{"bad name", `{"bad name": {"command": "x"}}`, "letters, digits, _ and -"},
		{"too large", long, "too large"},
		{"too large in bytes", "{\"command\": \"" + strings.Repeat("é", 150000) + "\"}", "too large"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newMCPEnv(t, twoServers)
			before := e.listFile()
			e.keys("a")
			e.paste(c.text)
			e.keys("enter")
			p := e.s.page.mcp.open.refused
			if !strings.HasPrefix(p, "Not added: ") || !strings.HasSuffix(p, "Nothing was saved.") || !strings.Contains(p, c.want) {
				t.Fatalf("refusal %q, want it to say %q", p, c.want)
			}
			if strings.Count(p, ". ") > 1 || strings.Contains(p, "\n") {
				t.Fatalf("not one plain sentence: %q", p)
			}
			if !e.s.MCPAddOpen() || e.listFile() != before || e.changes != 0 || len(e.s.page.mcp.open.typed) != 0 {
				t.Fatal("a refusal wrote, closed the box or kept the text")
			}
			e.paste(pastedServer)
			e.keys("enter")
			if e.question() == "" {
				t.Fatalf("the box did not take a fresh paste after a refusal:\n%s", e.addBox())
			}
		})
	}
}

func TestMCPAddRefusesWhatItCannotCheck(t *testing.T) {
	setup := map[string]func(e *mcpEnv){
		"claude uses the name": func(e *mcpEnv) { e.claudeHas(`{"files": {"command": "theirs"}}`); e.reload() },
		"claude's file unreadable": func(e *mcpEnv) {
			_ = os.WriteFile(e.claude+"/.claude.json", []byte("{broken"), 0o600)
			e.reload()
		},
		"claude not read yet": func(e *mcpEnv) { e.s.page.mcp.reading = mcpReadRunning },
		"list refused": func(e *mcpEnv) {
			_ = os.WriteFile(e.ws.MCPPath(), []byte(`{"version": 9, "servers": {}}`), 0o600)
			e.reload()
		},
	}
	want := map[string]string{
		"claude uses the name":     "Claude Code already has a server with that name",
		"claude's file unreadable": "can't tell whether Claude Code already uses that name",
		"claude not read yet":      "still reading Claude Code's servers",
		"list refused":             "Arbor's list is refused",
	}
	for name, prep := range setup {
		t.Run(name, func(t *testing.T) {
			e := newMCPEnv(t, "")
			prep(e)
			before := e.listFile()
			e.keys("a")
			e.paste(pastedServer)
			e.keys("enter")
			p := e.s.page.mcp.open.refused
			if !strings.Contains(p, want[name]) || !strings.HasSuffix(p, "Nothing was saved.") || e.s.page.mcp.mode != mcpAdd {
				t.Fatalf("refusal %q", p)
			}
			if e.listFile() != before || e.changes != 0 {
				t.Fatal("wrote")
			}
		})
	}
}

func TestMCPAddAsksForAMissingName(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste(`{"type": "http", "url": "https://h.example/mcp?key=sekret-url", "headers": {"Authorization": "Bearer sekret-hdr"}}`)
	e.keys("enter")
	if e.s.page.mcp.open.stage != addName || !strings.Contains(e.addBox(), "Name the server") || strings.Contains(e.addBox(), "sekret") {
		t.Fatalf("no name asked:\n%s", e.addBox())
	}
	e.keys("enter")
	if e.s.page.mcp.open.stage != addName || !strings.Contains(e.s.page.mcp.open.refused, "Type a name") {
		t.Fatal("an empty name was taken")
	}
	e.paste("bad name!")
	e.keys("enter")
	if !strings.Contains(e.s.page.mcp.open.refused, "letters, digits, _ and -") || e.changes != 0 || len(e.s.page.mcp.open.typed) != 0 {
		t.Fatalf("refusal %q", e.s.page.mcp.open.refused)
	}
	e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyCtrlU})
	e.paste("remote-one")
	e.keys("enter", "y")
	sv, ok := e.server("remote-one")
	if !ok || sv.Def.URL == "" || e.changes != 1 {
		t.Fatalf("not added: %v %+v", ok, sv)
	}
}

func TestMCPAddReplacesAndKeepsThePlace(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	before := e.listFile()
	e.keys("a")
	e.paste(`{"gh": {"command": "gh-new", "env": {"GH_TOKEN": "sekret-new"}}}`)
	e.keys("enter")
	q := e.question()
	if !strings.HasPrefix(q, "Replace gh in Arbor's list? 3 values are hidden above. y/n") || !strings.Contains(e.shown(), "already") || !strings.Contains(e.shown(), "runs: gh-mcp") || !strings.Contains(e.shown(), "runs: gh-new") || strings.Contains(e.shown(), "sekret") {
		t.Fatalf("question %q\n%s", q, e.shown())
	}
	e.keys("n")
	if e.listFile() != before || e.changes != 0 {
		t.Fatal("n replaced it")
	}
	e.keys("a")
	e.paste(`{"gh": {"command": "gh-new", "env": {"GH_TOKEN": "sekret-new"}}}`)
	e.keys("enter", "y")
	sv, _ := e.server("gh")
	if !sv.All || sv.Def.Command != "gh-new" || e.changes != 1 || !strings.Contains(e.h.notice, "Replaced gh") {
		t.Fatalf("replace: %+v %q", sv, e.h.notice)
	}
}

func TestMCPAddReplaceOfAnOffServerStaysOff(t *testing.T) {
	e := newMCPEnv(t, `{"version": 1, "servers": {"gh": {"all": true, "off": true, "server": {"command": "gh-mcp"}}}}`)
	e.keys("a")
	e.paste(`{"gh": {"command": "gh-new"}}`)
	e.keys("enter", "y")
	sv, _ := e.server("gh")
	if mcpview.IsOn(sv.MCPEntry, nil) || !sv.All || sv.Def.Command != "gh-new" || !strings.Contains(e.h.notice, "stays off") {
		t.Fatalf("%+v %q", sv, e.h.notice)
	}
}

func TestMCPAddQuestionClosesWhenTheListChanges(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.keys("a")
	e.paste(pastedServer)
	e.keys("enter")
	other := strings.Replace(twoServers, `"servers": {`, `"servers": {"files": {"all": true, "server": {"command": "someone-else"}}, `, 1)
	if err := os.WriteFile(e.ws.MCPPath(), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.handleMCPListChanged(e.h)
	if e.s.page.mcp.mode != mcpBrowse || !strings.Contains(e.h.notice, "look again") {
		t.Fatalf("the question stayed open: %v %q", e.s.page.mcp.mode, e.h.notice)
	}
	if sv, _ := e.server("files"); sv.Def.Command != "someone-else" {
		t.Fatal("the other change was overwritten")
	}
}

func TestMCPAddBoxSurvivesAChangeElsewhere(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.keys("a")
	e.paste(pastedServer)
	e.s.handleMCPListChanged(e.h)
	if !e.s.MCPAddOpen() || len(e.s.page.mcp.open.typed) == 0 {
		t.Fatal("the box was closed by a change elsewhere")
	}
}

func TestMCPAddWriteRefusedWhenTheEntryChangedAfterTheQuestion(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.keys("a")
	e.paste(pastedServer)
	e.keys("enter")
	other := strings.Replace(twoServers, `"servers": {`, `"servers": {"files": {"all": true, "server": {"command": "someone-else"}}, `, 1)
	if err := os.WriteFile(e.ws.MCPPath(), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	e.keys("y")
	if sv, _ := e.server("files"); sv.Def.Command != "someone-else" || !strings.Contains(e.h.notice, "Nothing changed") {
		t.Fatalf("overwrote: %+v %q", sv.Def, e.h.notice)
	}
}

func TestMCPAddRowOpensTheBox(t *testing.T) {
	e := newMCPEnv(t, "")
	e.to("Add a server")
	if !strings.Contains(e.shown(), "arbor mcp add NAME") {
		t.Fatalf("the row does not say how:\n%s", e.shown())
	}
	e.keys("enter")
	if !e.s.MCPAddOpen() {
		t.Fatal("Enter on the row did not open the box")
	}
	e.keys("esc")
	e.to("Add a server")
	e.keys(" ")
	if !e.s.MCPAddOpen() {
		t.Fatal("Space on the row did not open the box")
	}
}

func TestMCPAddTypedBurstGoesToTheBox(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(`{"x": {"command": "dy"}}`)})
	e.keys("enter", "y")
	if sv, ok := e.server("x"); !ok || sv.Def.Command != "dy" {
		t.Fatalf("not added: %+v", sv)
	}
}

const tokenDef = `{"command": "x", "env": {"TOKEN": "sekret-env"}}`

func (e *mcpEnv) everything() string {
	return e.addBox() + e.frame + e.s.List(100, 40) + e.h.notice + e.s.page.mcp.open.refused
}

func TestMCPAddNameStepNeverShowsOrQuotesAPaste(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste(tokenDef)
	e.keys("enter")
	if !e.s.MCPAddNaming() {
		t.Fatal("no name step")
	}
	e.paste(tokenDef)
	e.keys("enter")
	if strings.Contains(e.everything(), "sekret") || strings.Contains(e.everything(), "TOKEN") || len(e.s.page.mcp.open.typed) != 0 {
		t.Fatalf("the name step shows or keeps a paste:\n%s", e.everything())
	}
	for _, r := range "sekret-env" {
		e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a b")})
	e.paste(strings.Repeat("n", 65))
	if strings.Contains(string(e.s.page.mcp.open.typed), " ") || len(e.s.page.mcp.open.typed) > 64 {
		t.Fatal("the name box took what a name can't hold")
	}
	if e.changes != 0 {
		t.Fatal("wrote")
	}
}

func TestMCPAddNameStepDropsTheTailOfARejectedPaste(t *testing.T) {
	mcpTailGap = time.Hour
	t.Cleanup(func() { mcpTailGap = 0 })
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste(tokenDef)
	e.keys("enter")
	for _, chunk := range []string{"{", "command", ":", " ", "sekretenv", "}"} {
		e.s.HandleKey(e.h, press(chunk))
	}
	if strings.Contains(e.everything(), "sekret") || len(e.s.page.mcp.open.typed) != 0 {
		t.Fatalf("the tail of a paste got into the name box:\n%s", e.everything())
	}
}

func unbracketed(e *mcpEnv, text string) []tea.Cmd {
	var cmds []tea.Cmd
	for _, line := range strings.SplitAfter(text, "\n") {
		body := strings.TrimSuffix(line, "\n")
		for i, word := range strings.Split(body, " ") {
			if i > 0 {
				cmd, _ := e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
				cmds = append(cmds, cmd)
			}
			if word != "" {
				cmd, _ := e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(word)})
				cmds = append(cmds, cmd)
			}
		}
		if strings.HasSuffix(line, "\n") {
			cmd, _ := e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyEnter})
			cmds = append(cmds, cmd)
		}
	}
	return cmds
}

func TestMCPAddUnbracketedPasteStaysTextAndTouchesNothingElse(t *testing.T) {
	mcpTailGap = time.Hour
	oldHold := mcpAnswerHold
	mcpAnswerHold = time.Hour
	t.Cleanup(func() { mcpTailGap, mcpAnswerHold = 0, oldHold })
	e := newMCPEnv(t, twoServers)
	before := e.listFile()
	e.to("gh:")
	e.s.page.mcp.addKeyAt = time.Time{}
	e.s.HandleKey(e.h, press("a"))
	cmds := unbracketed(e, "{\n  \"mcpServers\": {\n    \"files\": {\"command\": \"files-mcp\", \"args\": [\"y\", \" \"]}\n  }\n}\n")
	if e.s.page.mcp.mode != mcpAdd || e.changes != 0 || e.listFile() != before {
		t.Fatalf("a line of the paste acted on its own: mode %v", e.s.page.mcp.mode)
	}
	for _, c := range cmds {
		run(e, c)
	}
	if e.s.page.mcp.mode != mcpAsk || e.question() == "" {
		t.Fatalf("the whole paste did not reach the question:\n%s", e.addBox())
	}
	e.draw()
	for _, k := range []tea.KeyMsg{{Type: tea.KeySpace, Runes: []rune{' '}}, {Type: tea.KeyEnter}, press("j"), press("d")} {
		e.s.HandleKey(e.h, k)
	}
	if e.s.page.mcp.mode != mcpAsk {
		t.Fatal("keys right behind the paste closed the question")
	}
	e.s.HandleKey(e.h, press("esc"))
	for _, k := range []tea.KeyMsg{{Type: tea.KeySpace, Runes: []rune{' '}}, {Type: tea.KeyEnter}, press("d"), press("y")} {
		e.s.HandleKey(e.h, k)
	}
	if e.listFile() != before || e.changes != 0 || e.s.page.mcp.mode != mcpBrowse {
		t.Fatalf("the tail of the paste reached the list: changes %d, mode %v", e.changes, e.s.page.mcp.mode)
	}
}

func TestMCPAddUnbracketedPasteEndingInYIsText(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	before := e.listFile()
	e.keys("a")
	cmds := unbracketed(e, "{\"files\": {\"command\": \"files-mcp\"}}\ny")
	for _, c := range cmds {
		run(e, c)
	}
	if e.listFile() != before || e.changes != 0 || e.s.page.mcp.mode != mcpAdd {
		t.Fatalf("the y was taken as an answer: mode %v", e.s.page.mcp.mode)
	}
	cmd, _ := e.s.HandleKey(e.h, press("enter"))
	run(e, cmd)
	if !strings.HasPrefix(e.s.page.mcp.open.refused, "Not added:") || e.listFile() != before {
		t.Fatalf("not refused: %q", e.s.page.mcp.open.refused)
	}
}

func TestMCPAddEnterAloneChecksAndAnEnterBehindATextIsANewline(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste("{\"x\": ")
	cmd1, _ := e.s.HandleKey(e.h, press("enter"))
	e.paste(`{"command": "c"}}`)
	run(e, cmd1)
	if e.s.page.mcp.mode != mcpAdd || e.s.page.mcp.open.refused != "" || !strings.Contains(string(e.s.page.mcp.open.typed), "\n") {
		t.Fatalf("the Enter behind more text was taken as Enter: %q", string(e.s.page.mcp.open.typed))
	}
}

func TestMCPAddQuestionShowsTheWholeDefinitionOnlyOnS(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste(pastedServer)
	e.keys("enter")
	if !strings.HasSuffix(e.question(), "y/n, or s to see everything first") || strings.Contains(e.shown(), "sekret") {
		t.Fatalf("question %q", e.question())
	}
	e.keys("s")
	if !strings.Contains(e.shown(), "sekret-env") || !strings.HasSuffix(e.question(), "saved off? y/n") {
		t.Fatalf("s did not show everything:\n%s", e.shown())
	}
	if e.changes != 0 {
		t.Fatal("wrote")
	}
	e.keys("y")
	if _, ok := e.server("files"); !ok {
		t.Fatal("y after s did not add")
	}
}

func TestMCPAddReplaceCountsHiddenValuesOfBothSides(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.keys("a")
	e.paste(`{"gh": {"command": "gh-new", "env": {"GH_TOKEN": "sekret-new"}}}`)
	e.keys("enter")
	if !strings.Contains(e.question(), "3 values are hidden above") {
		t.Fatalf("question %q", e.question())
	}
}

func TestMCPAddCountsLinesWhateverTheNewline(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste("a\r\nb\rc\nd")
	if !strings.Contains(e.addBox(), "pasted: 4 lines") {
		t.Fatal(e.addBox())
	}
}

func TestMCPAddBoxKeyLineSaysWhatEnterDoes(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste("{")
	e.draw()
	flat := strings.Join(strings.Fields(e.frame), " ")
	if !strings.Contains(flat, "↵ checks it") || !strings.Contains(flat, "Ctrl+U clears") || strings.Contains(flat, "saves") {
		t.Fatalf("key line wrong:\n%s", e.frame)
	}
	e.paste(`}`)
	e.keys("enter")
	e.paste("")
	e.keys("esc")
	e.keys("a")
	e.paste(`{"command": "c"}`)
	e.keys("enter")
	e.draw()
	flat = strings.Join(strings.Fields(e.frame), " ")
	if !strings.Contains(flat, "↵ checks the name") || strings.Contains(flat, "saves") {
		t.Fatalf("name key line wrong:\n%s", e.frame)
	}
}

func TestMCPAddQuestionCountsUnknownFieldsInsteadOfNamingThem(t *testing.T) {
	e := newMCPEnv(t, "")
	e.keys("a")
	e.paste(`{"x": {"command": "c", "cwd": "/sekret-dir", "autoApprove": ["t"]}}`)
	e.keys("enter")
	shown := e.shown()
	if !strings.Contains(shown, "2 fields Arbor does not know are left out") || strings.Contains(shown, "cwd") || strings.Contains(shown, "autoApprove") {
		t.Fatalf("unknown fields not counted:\n%s", shown)
	}
}

func fakeClock(t *testing.T) (advance func(time.Duration)) {
	clk := time.Unix(1000, 0)
	was, wasGap := MCPNow, mcpTailGap
	MCPNow, mcpTailGap = func() time.Time { return clk }, 25*time.Millisecond
	t.Cleanup(func() { MCPNow, mcpTailGap = was, wasGap })
	return func(d time.Duration) { clk = clk.Add(d) }
}

func TestMCPAddTailAfterTheBoxClosesNeverActs(t *testing.T) {
	advance := fakeClock(t)
	e := newMCPEnv(t, twoServers)
	provider, tab, before := e.s.Settings.Provider, e.s.page.tab, e.listFile()
	e.to("gh:")
	e.s.HandleKey(e.h, press("a"))
	advance(time.Millisecond)
	e.s.HandleKey(e.h, press("esc"))
	for _, k := range []tea.KeyMsg{press("n"), {Type: tea.KeySpace, Runes: []rune{' '}}, {Type: tea.KeyEnter}, press("s"), press("]"), press("["), {Type: tea.KeyTab}, press("/"), press("j"), press("k"), press("w"), press("d"), press("y")} {
		advance(5 * time.Millisecond)
		e.s.HandleKey(e.h, k)
	}
	if e.s.Settings.Provider != provider || e.s.page.tab != tab || e.listFile() != before || e.changes != 0 || e.s.SearchOpen() || e.s.page.mcp.mode != mcpBrowse {
		t.Fatalf("a key of the tail acted: provider %v tab %v changes %d", e.s.Settings.Provider, e.s.page.tab, e.changes)
	}
}

func TestMCPAddTailOfEscJKThenSpaceIsDropped(t *testing.T) {
	advance := fakeClock(t)
	e := newMCPEnv(t, twoServers)
	before := e.listFile()
	e.to("gh:")
	e.s.HandleKey(e.h, press("a"))
	e.s.HandleKey(e.h, press("esc"))
	for _, k := range []tea.KeyMsg{press("j"), press("k"), {Type: tea.KeySpace, Runes: []rune{' '}}} {
		advance(10 * time.Millisecond)
		e.s.HandleKey(e.h, k)
	}
	if e.listFile() != before || e.changes != 0 {
		t.Fatal("the space of the tail turned a server off")
	}
}

func TestMCPAddTailThatOutlastsOneGapIsDroppedUntilTheStreamIsQuiet(t *testing.T) {
	advance := fakeClock(t)
	e := newMCPEnv(t, twoServers)
	e.to("gh:")
	e.s.HandleKey(e.h, press("a"))
	e.s.HandleKey(e.h, press("esc"))
	before := e.listFile()
	for i := 0; i < 20; i++ {
		advance(20 * time.Millisecond)
		e.s.HandleKey(e.h, press("j"))
		e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	}
	if e.listFile() != before || e.changes != 0 {
		t.Fatal("a long tail got through")
	}
	advance(30 * time.Millisecond)
	e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	if e.changes != 1 {
		t.Fatal("a key after the stream went quiet was still dropped")
	}
}

func TestMCPAddRefusalPassesFileTextThroughVisible(t *testing.T) {
	e := newMCPEnv(t, "")
	e.s.page.mcp.cfg.Refused = "bad\x1b[31mpath"
	e.keys("a")
	e.paste(pastedServer)
	e.keys("enter")
	if p := e.s.page.mcp.open.refused; strings.ContainsRune(p, 0x1b) || !strings.Contains(p, "path") {
		t.Fatalf("refusal %q", p)
	}
	e.s.page.mcp.cfg.Refused = ""
	e.s.page.mcp.problems = []string{"dir\x07/.claude.json"}
	e.keys("enter")
	if p := e.s.page.mcp.open.refused; strings.ContainsRune(p, 7) || !strings.Contains(p, ".claude.json") {
		t.Fatalf("refusal %q", p)
	}
}
