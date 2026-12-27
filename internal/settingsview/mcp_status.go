package settingsview

import (
	"os"
	"strings"

	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// mcpArborExe is Arbor's own program, as the lines for Grok and Antigravity
// name it.
var mcpArborExe = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

var mcpOtherPrograms = []struct{ word, name string }{
	{workspace.MCPGrok, "Grok"},
	{workspace.MCPAntigravity, "Antigravity"},
}

// mcpAddLine is, for one of the programs that keep their own list, what the
// MCP tab says about adding a server there: the line to run once (Copy, when
// it can be copied as it is) or why there is none.
type mcpAddLine struct {
	Program string
	Words   string
	Copy    string
}

func (s *State) mcpAddLines(sv workspace.MCPServer) []mcpAddLine {
	if s.page.mcp.cfg.Path == "" {
		return nil
	}
	exe := mcpArborExe()
	var out []mcpAddLine
	for _, p := range mcpOtherPrograms {
		shown, hidden := sv, false
		if sv.Def.Remote() {
			if masked := mcpview.MaskURL(sv.Def.URL); masked != sv.Def.URL {
				shown.Def.URL, hidden = masked, true
			}
		}
		h, err := workspace.MCPHandoffFor(p.word, []workspace.MCPServer{shown}, exe, s.mcpDir(), "")
		switch {
		case err != nil:
			out = append(out, mcpAddLine{Program: p.name, Words: p.name + ": no line to add it (" + mcpview.Visible(err.Error()) + ")."})
		case len(h.AddLines) > 0 && hidden:
			out = append(out, mcpAddLine{Program: p.name, Words: p.name + " (its address has a value hidden here as " + mcpview.Masked + ": write the real one in): " + mcpview.Visible(h.AddLines[0].Line)})
		case len(h.AddLines) > 0:
			out = append(out, mcpAddLine{Program: p.name, Words: p.name + ": " + mcpview.Visible(h.AddLines[0].Line), Copy: h.AddLines[0].Line})
		case len(h.Skipped) > 0:
			out = append(out, mcpAddLine{Program: p.name, Words: p.name + ": no line to add it (" + mcpview.Visible(h.Skipped[0].Reason) + ")."})
		}
	}
	return out
}

// mcpAddWords are, for one of Arbor's servers, the line to run once to add
// it to the MCP list of Grok and of Antigravity, which keep their own: Arbor
// never runs it. A server a program can't take says why instead.
func (s *State) mcpAddWords(sv workspace.MCPServer) string {
	var out string
	for _, l := range s.mcpAddLines(sv) {
		out += " " + l.Words
	}
	return out
}

// mcpCopyKeys says which keys copy the lines of a server as they are: y for
// the first program's, Y for the second's.
func (s *State) mcpCopyKeys(sv workspace.MCPServer) string {
	var parts []string
	for i, l := range s.mcpAddLines(sv) {
		if l.Copy != "" {
			parts = append(parts, string("yY"[i])+" copies the "+l.Program+" line")
		}
	}
	return strings.Join(parts, " · ")
}

// MCPCopyHost is what the MCP tab asks the shell to copy a line to the
// clipboard (a wrapped line in a bordered pane does not copy cleanly). It
// returns what to tell the person.
type MCPCopyHost interface {
	CopyText(text string) string
}

func (s *State) mcpCopyAdd(h Host, sv workspace.MCPServer, which int) {
	lines := s.mcpAddLines(sv)
	if which >= len(lines) || lines[which].Copy == "" {
		h.Notice("There is no line to copy for that program")
		return
	}
	c, ok := h.(MCPCopyHost)
	if !ok {
		h.Notice("Arbor can't copy here: type the line shown on the right")
		return
	}
	h.Notice(c.CopyText(lines[which].Copy))
}

func (s *State) mcpSignInWords(name string) string {
	if s.page.mcp.signIn.NoticeOff(name) {
		return " The sign-in notice is off for this server."
	}
	return " The status bar says once, for each program, when an agent starts with this server that it may need a sign-in."
}

func (s *State) mcpToggleSignIn(h Host, sv workspace.MCPServer) {
	if !sv.Def.Remote() {
		h.Notice(mcpview.Visible(sv.Name) + " is a local server: it has no sign-in notice")
		return
	}
	if s.page.mcp.cfg.Path == "" {
		h.Notice("The sign-in notice can't be saved: Arbor's folder is not known")
		return
	}
	off := !s.page.mcp.signIn.NoticeOff(sv.Name)
	if err := mcpview.SetSignInOff(s.mcpDir(), sv.Name, off); err != nil {
		h.Notice("The sign-in notice could not be saved: " + mcpview.Visible(err.Error()))
		return
	}
	s.readSignIn()
	said := "The sign-in notice for " + mcpview.Visible(sv.Name) + " is on"
	if off {
		said = "The sign-in notice for " + mcpview.Visible(sv.Name) + " is off"
	}
	if aside := mcpview.TakeSignInSetAside(s.mcpDir()); aside != "" {
		said += ". " + aside
	}
	h.Notice(said)
}
