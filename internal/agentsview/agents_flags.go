package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/programs"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the Command line of the c picker: the owner's own flags for
// claude, added on top of the command Arbor was going to run anyway.
//
// The idea in plain words: Arbor builds claude's command line, and today the
// only way to add something to it (an extra folder, a debug switch) was to
// start claude by hand. The Command line shows what Arbor will run, dim, and
// Enter on it opens a text box for the extra words. They are split like a
// shell would split them but reach claude as separate arguments, never through
// a shell. The flags Arbor decides itself are refused with the reason. The
// words are saved on the agent's record (tree.Node.AgentFlags), so every later
// start of that agent (restart, R, :close, w) gives them again. NAME=value
// words at the start are environment settings for that agent only
// (tmuxdesk.SplitEnvWords): the Command line shows them before "claude".

// flagsPrompt is the question the text box asks.
const flagsPrompt = "Extra flags for claude (quotes work), such as --add-dir ~/data --verbose; NAME=value words first set a variable"

// extraFlagWords turns the saved or typed text into the words to pass. The
// second result is the reason it can't be used, "" when it can.
func (m *State) extraFlagWords(text string) ([]string, string) {
	if text == "" {
		return nil, ""
	}
	words, err := tmuxdesk.ParseExtraFlags(text, m.host.UserHome())
	if err != nil {
		return nil, "Extra flags: " + tmuxdesk.WithoutQuoting(err)
	}
	return words, ""
}

func (m *State) typedFlagWords(text string) ([]string, string) {
	if text == "" {
		return nil, ""
	}
	words, err := tmuxdesk.ParseExtraFlags(text, m.host.UserHome())
	if err != nil {
		return nil, "Extra flags: " + err.Error()
	}
	return words, ""
}

// openFlagsBox opens the text box on top of the picker, holding the flags
// typed before. A program without extra flags opens none: flags typed for
// another program are cleared, and the picker says why.
func (m *State) openFlagsBox(p *agentPicker) {
	mn := &pickerMenu{kind: choiceFlags, typing: true}
	if k := pickerKind(p.runWord()); p.Flags != "" && p.FlagsFrom == "" && !k.Has(programs.ExtraFlags) {
		p.Flags = ""
		m.syncPicker(p)
		p.Note = "Cleared the extra flags. " + k.Lacks(programs.ExtraFlags)
		m.host.SetNotice(p.Note)
		return
	}
	if k := pickerKind(p.runWord()); p.Identity != nil && !k.Has(programs.ExtraFlags) {
		name := common.CleanLine(p.Identity.identityName(), 24)
		p.Note = name + " starts on " + k.Name + " here: extra flags are for Claude Code agents only"
		if p.Identity.Role.Backend == k.ID {
			p.Note = name + " is " + strings.ToLower(k.Article()) + " " + k.Name + " identity: extra flags are for Claude Code agents only"
		}
		m.host.SetNotice(p.Note + ". " + k.Lacks(programs.ExtraFlags))
		return
	}
	if k := pickerKind(p.runWord()); !k.Has(programs.ExtraFlags) {
		p.Note = k.Lacks(programs.ExtraFlags)
		m.host.SetNotice(p.Note)
		return
	}
	in := ui.NewInput()
	in.Prompt = "> "
	in.Width = 60
	in.CharLimit = 600
	in.SetValue(p.Flags)
	in.CursorEnd()
	in.Focus()
	mn.input = in
	p.Menu = mn
}

// flagsTypingKey handles a key in the extra flags box: Esc closes it and keeps
// what was there, Enter checks the text and keeps it (an empty box clears
// the flags), anything else is typed. A refused text stays open with the reason.
func (m *State) flagsTypingKey(p *agentPicker, msg tea.KeyMsg) tea.Cmd {
	mn := p.Menu
	switch msg.String() {
	case "esc":
		p.Menu = nil
		return nil
	case "enter":
		words, why := m.typedFlagWords(mn.input.Value())
		if why != "" {
			mn.note = why
			return nil
		}
		p.Flags, p.FlagsFrom = tmuxdesk.JoinFlags(words), "" // the owner's own now
		p.Menu = nil
		p.Cursor = 0 // back on the start line: Enter starts the agent as set up
		m.syncPicker(p)
		return nil
	}
	mn.note = ""
	var cmd tea.Cmd
	mn.input, cmd = mn.input.Update(msg)
	return cmd
}
