package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/mcpview"
)

func withExe(t *testing.T) {
	t.Helper()
	was := mcpArborExe
	t.Cleanup(func() { mcpArborExe = was })
	mcpArborExe = func() string { return "/opt/arbor/bin/arbor" }
}

func TestServerRowsSayEveryProgramThatHasTheNameToo(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	tag := func(name string) string {
		for _, r := range e.s.mcpRowList() {
			if r.kind == mcpRowServer && r.server.Name == name {
				return r.row.Tag
			}
		}
		t.Fatalf("no server %s", name)
		return ""
	}
	if tag("gh") != "" {
		t.Fatalf("a tag with nothing else defining the name: %q", tag("gh"))
	}
	e.s.page.mcp.imports = []mcpview.ImportServer{
		{Name: "gh", Places: []mcpview.ImportPlace{{Program: mcpview.ProgramCodex, Path: "/c/config.toml"}}},
		{Name: "gh", Places: []mcpview.ImportPlace{{Program: mcpview.ProgramOpenCode, Path: "/o/opencode.json"}, {Program: mcpview.ProgramGrok, Path: "/g/config.toml"}}},
	}
	if got := tag("gh"); got != "also in Codex, OpenCode" {
		t.Fatalf("tag %q", got)
	}
	e.s.page.mcp.clash = map[string][]string{"gh": {"your settings"}}
	if got := tag("gh"); got != "also in Claude Code, Codex, OpenCode" {
		t.Fatalf("with Claude's own too: %q", got)
	}
	e.to("gh:")
	lines := strings.Join(e.s.mcpDetail().Extra, "\n")
	for _, want := range []string{"also in Codex (/c/config.toml): ", "also in OpenCode (/o/opencode.json): ", "also in Claude Code (your settings): "} {
		if !strings.Contains(lines, want) {
			t.Errorf("the detail lacks %q:\n%s", want, lines)
		}
	}
}

func TestServerDetailGivesGrokAndAntigravityTheirOneTimeLineWithoutSecrets(t *testing.T) {
	withExe(t)
	e := newMCPEnv(t, twoServers)
	e.to("gh:")
	d := e.s.mcpDetail()
	if !strings.Contains(d.Explain, "Grok and Antigravity keep their own MCP list") {
		t.Errorf("the detail does not say they keep their own list: %q", d.Explain)
	}
	for _, want := range []string{"Grok: grok mcp add gh -- /opt/arbor/bin/arbor mcp run --home " + e.fake.home + " --name gh", "Antigravity: agy mcp add gh -- /opt/arbor/bin/arbor mcp run --home " + e.fake.home + " --name gh"} {
		if !strings.Contains(d.Explain, want) {
			t.Errorf("the explanation lacks %q:\n%s", want, d.Explain)
		}
	}
	e.to("remote:")
	d = e.s.mcpDetail()
	if strings.Contains(d.Explain, "sekret-three") || !strings.Contains(d.Explain, "Grok: no line to add it (its address holds what looks like a secret") || !strings.Contains(d.Explain, "Antigravity: no line to add it") {
		t.Errorf("a remote server's lines:\n%s", d.Explain)
	}
}

func TestNTurnsTheSignInNoticeOffAndOnAndSavesIt(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.to("remote:")
	if !strings.Contains(e.s.mcpDetail().Keys, "n turns the sign-in notice off or on") {
		t.Fatalf("keys %q", e.s.mcpDetail().Keys)
	}
	e.keys("n")
	if !mcpview.LoadSignIn(e.fake.home).NoticeOff("remote") || !strings.Contains(e.h.notice, "sign-in notice for remote is off") {
		t.Fatalf("off: %+v %q", mcpview.LoadSignIn(e.fake.home), e.h.notice)
	}
	if !strings.Contains(e.s.mcpDetail().Explain, "The sign-in notice is off for this server.") {
		t.Fatalf("the detail does not say it is off: %q", e.s.mcpDetail().Explain)
	}
	e.keys("n")
	if mcpview.LoadSignIn(e.fake.home).NoticeOff("remote") || !strings.Contains(e.h.notice, "sign-in notice for remote is on") {
		t.Fatalf("on: %+v %q", mcpview.LoadSignIn(e.fake.home), e.h.notice)
	}
	e.to("gh:")
	if strings.Contains(e.s.mcpDetail().Keys, "sign-in") {
		t.Fatalf("a local server offers a sign-in notice: %q", e.s.mcpDetail().Keys)
	}
	e.keys("n")
	if mcpview.LoadSignIn(e.fake.home).NoticeOff("gh") || !strings.Contains(e.h.notice, "is a local server") {
		t.Fatalf("n on a local server: %q", e.h.notice)
	}
}

func TestArborToolsRowIsOnByDefaultAndSaved(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowArborTools
	if i := indexOfRow(tabSettingRows(TabAgents), r); i < 0 || sectionOfRow(TabAgents, i) != "What agents are told" {
		t.Fatalf("%s is not in Agents › What agents are told", r.Title())
	}
	if r.label() != "Arbor's tools" || r.explanation() == "" || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q", r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "on" || !s.Settings.ArborTools() {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	if s.Settings.ArborTools() || s.SettingValue(r) != "off" {
		t.Errorf("after a press: %q", s.SettingValue(r))
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.ArborTools() {
		t.Errorf("file: %+v, %v", back, err)
	}
	s.changeSetting(h, r, false)
	if !s.Settings.ArborTools() {
		t.Error("a second press did not turn it back on")
	}
}

func TestTheNoticesAfterAChangeNameEveryProgramThatGetsTheList(t *testing.T) {
	for _, say := range []string{mcpGetsNow, mcpLosesNow} {
		if !strings.Contains(say, "Codex, OpenCode and Muse Code ones") {
			t.Errorf("a notice names only Claude: %q", say)
		}
	}
}

type copyingHost struct {
	*fakeHost
	copied []string
}

func (c *copyingHost) CopyText(text string) string {
	c.copied = append(c.copied, text)
	return "Copied"
}

func TestYCopiesTheAddLineAsItIsAndTheKeysSayWhichProgram(t *testing.T) {
	withExe(t)
	e := newMCPEnv(t, twoServers)
	e.to("gh:")
	sv, _ := e.server("gh")
	h := &copyingHost{fakeHost: e.h}
	want := "grok mcp add gh -- /opt/arbor/bin/arbor mcp run --home " + e.fake.home + " --name gh"
	line := ""
	for _, l := range e.s.mcpAddLines(sv) {
		if l.Program == "Grok" {
			line = l.Copy
		}
	}
	if !strings.HasPrefix(line, "grok mcp add gh -- /opt/arbor/bin/arbor mcp run") {
		t.Fatalf("the Grok line is %q (want it to start as %q)", line, want)
	}
	e.s.mcpCopyAdd(h, sv, 0)
	if len(h.copied) != 1 || h.copied[0] != line || strings.ContainsAny(h.copied[0], "\n\r") {
		t.Fatalf("copied %q, the line is %q", h.copied, line)
	}
	if !strings.Contains(e.s.mcpDetail().Explain, "Grok: "+line) {
		t.Errorf("the pane does not show the line it copies:\n%s", e.s.mcpDetail().Explain)
	}
	if keys := e.s.mcpDetail().Keys; !strings.Contains(keys, "y copies the Grok line") || !strings.Contains(keys, "Y copies the Antigravity line") {
		t.Errorf("keys %q", keys)
	}
	e.s.mcpCopyAdd(h, sv, 1)
	if len(h.copied) != 2 || !strings.HasPrefix(h.copied[1], "agy mcp add gh -- ") {
		t.Errorf("copied %q", h.copied)
	}
}

func TestNothingIsCopiedForAServerWithNoUsableLineOrOnAHostThatCannot(t *testing.T) {
	withExe(t)
	e := newMCPEnv(t, twoServers)
	e.to("remote:")
	sv, _ := e.server("remote")
	h := &copyingHost{fakeHost: e.h}
	e.s.mcpCopyAdd(h, sv, 0)
	if len(h.copied) != 0 || !strings.Contains(e.h.notice, "no line to copy") {
		t.Errorf("a server with a secret in its address: copied %q, said %q", h.copied, e.h.notice)
	}
	if strings.Contains(e.s.mcpDetail().Keys, "copies") {
		t.Errorf("keys offer a copy: %q", e.s.mcpDetail().Keys)
	}
	e.to("gh:")
	gh, _ := e.server("gh")
	e.s.mcpCopyAdd(e.h, gh, 0)
	if !strings.Contains(e.h.notice, "can't copy here") {
		t.Errorf("a host that cannot copy said %q", e.h.notice)
	}
}

func TestOldListWordsNameEveryProgramThatKeepsOne(t *testing.T) {
	claude := []MCPAgent{{Key: "claude:a1", Name: "fixer"}}
	mixed := []MCPAgent{{Key: "claude:a1", Name: "fixer"}, {Key: "codex:cx1", Name: "cx1", Label: "Codex"}}
	if got := mcpOldWords(claude); !strings.HasPrefix(got, "1 running Claude agent keeps the old list") {
		t.Errorf("claude only: %q", got)
	}
	if got := mcpOldWords(mixed); !strings.HasPrefix(got, "2 running agents keep the old list") {
		t.Errorf("mixed: %q", got)
	}
	e := newMCPEnv(t, twoServers)
	e.s.page.mcp.old = mixed
	d := e.s.mcpOldDetail()
	if strings.Contains(d.Explain, "Codex agents are not affected") || !strings.Contains(d.Explain, "Claude Code, Codex, OpenCode or Muse Code") || d.Value != "2 running agents" {
		t.Errorf("detail %+v", d)
	}
}
