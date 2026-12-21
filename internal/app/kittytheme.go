package app

import (
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/ui"
)

// The kitty theme follower. The idea in plain words: when the
// Theme setting is "kitty" (shown as "terminal"), Arbor looks at kitty's
// theme file about once a second, and when the file has changed it reads it
// again and repaints. No
// file watcher: asking the file system "did it change?" once a second is
// enough and needs nothing extra.
//
// With no theme file to read, the palette comes from the terminal's own
// colours, asked once at startup (ui.TerminalPalette, task "look"), so the
// list matches the terminal; when the terminal did not say, Arbor paints no
// background at all.
//
// Everything here runs inside Update, on the bubbletea goroutine, which is
// why ui.ApplyTheme needs no lock.

// themePollEvery is how often the theme file is checked.
const themePollEvery = time.Second

// themeTickMsg is the once-a-second check.
type themeTickMsg struct{ same bool }

// themeState is the follower's memory.
type themeState struct {
	kitty   bool      // the kitty palette (or the fallback for it) is applied
	polling bool      // a themeTickMsg is on its way
	failed  bool      // the file could not be read at the last look
	mtime   time.Time // modification time at the last successful read
	size    int64
	pushed  ui.Palette // the palette the tmux borders were last given
	pushOK  bool       // pushed holds one
	logos   logoState
}

// borderCmd gives the shown agent's tmux border the colours of the palette in
// use (with the chosen accent over it) when they changed since the last time
// (both Colours modes, so the border always matches the list). It is nil when nothing changed.
func (m *Model) borderCmd() tea.Cmd {
	p := ui.CurrentPalette()
	if m.theme.pushOK && m.theme.pushed == p {
		return nil
	}
	cmd := m.agents.BorderLookCmd(ui.TmuxColour(p.Border), ui.TmuxColour(p.Accent))
	if cmd != nil {
		m.theme.pushed, m.theme.pushOK = p, true
	}
	return cmd
}

func (m *Model) themeLook() tea.Cmd {
	path, t := ui.KittyThemePath(), m.theme
	return tea.Tick(themePollEvery, func(time.Time) tea.Msg { return themeTickMsg{same: themeUnchanged(path, t)} })
}

// wantsKittyTheme is the saved Theme setting.
func (m *Model) wantsKittyTheme() bool {
	return m.keys.Settings.UsesKittyTheme()
}

// themeSync makes the colours match the Colours and Accent settings. It is cheap when
// nothing changed, so Init and every Update call it. It returns the command
// that starts the once-a-second check, when one is needed.
func (m *Model) themeSync() tea.Cmd {
	t := &m.theme
	ui.SetAccent(m.keys.Settings.AccentColour()) // wins over the palette, whichever one it is
	ui.SetProgramLetters(m.keys.Settings.ProgramLetters())
	ui.SetProgramLogos(m.theme.logos.ready && m.keys.Settings.ProgramLogos())
	resume := m.logoResume()
	want := m.wantsKittyTheme()
	switch {
	case want && !t.kitty:
		t.kitty = true
		t.mtime, t.size, t.failed = time.Time{}, 0, false
		m.themeReload(true)
	case !want && t.kitty:
		t.kitty = false
		ui.ApplyTheme(ui.ArborPalette)
		ui.SetThemeNote("")
	}
	if want && !t.polling {
		t.polling = true
		return tea.Batch(m.themeLook(), m.borderCmd(), resume)
	}
	return tea.Batch(m.borderCmd(), resume)
}

// themeTick is one check of the file. It repaints only when the file changed
// (or came back, or went missing), and asks for the next check while the
// setting is still kitty.
func (m *Model) themeTick() tea.Cmd {
	t := &m.theme
	if !m.wantsKittyTheme() {
		t.polling = false
		return nil
	}
	m.themeReload(false)
	return tea.Batch(m.themeLook(), m.borderCmd())
}

// themeReload reads the theme file and applies it. With force it does so even
// when the file looks unchanged. A missing or unreadable file gives the
// terminal's own colours (noThemeFile) and a one-line note for the Theme row;
// it never fails harder.
func (m *Model) themeReload(force bool) {
	t := &m.theme
	path := ui.KittyThemePath()
	info, err := os.Stat(path)
	if err != nil {
		if !t.failed || force {
			t.failed = true
			noThemeFile()
		}
		return
	}
	if !force && !t.failed && info.ModTime().Equal(t.mtime) && info.Size() == t.size {
		return
	}
	p, sets, err := ui.LoadKitty(path)
	if err != nil {
		t.failed = true
		noThemeFile()
		return
	}
	t.failed = false
	t.mtime, t.size = info.ModTime(), info.Size()
	ui.ApplyTheme(p)
	if sets {
		ui.SetThemeNote("")
	} else {
		ui.SetThemeNote("Your kitty theme file sets no colours, so Arbor is using its own.")
	}
}

// noThemeFile applies the palette for when the kitty theme file cannot be
// read: the one built from the terminal's own colours, or, when the terminal
// did not say them (or was not asked in this run), no background at all. The
// Theme row's note says which.
func noThemeFile() {
	tc, asked := ui.TerminalColours()
	ui.ApplyTheme(ui.TerminalPalette(tc))
	switch {
	case !asked:
		ui.SetThemeNote("Arbor draws on your terminal's own background for now; it picks up your terminal's colours the next time it starts.")
	case tc.BG != "":
		ui.SetThemeNote("Arbor is using your terminal's colours.")
	default:
		ui.SetThemeNote("Your terminal did not say its colours, so Arbor draws on its own background.")
	}
}

// WantsTerminalColours is whether Arbor should ask the terminal for its
// colours at startup: only when the saved Theme is the terminal one and the
// kitty theme file cannot be read, so the answer will be used. Otherwise
// nothing is asked (the Mac with its theme file, or Arbor's own colours).
func (m *Model) WantsTerminalColours() bool {
	if !m.wantsKittyTheme() {
		return false
	}
	_, err := os.ReadFile(ui.KittyThemePath())
	return err != nil
}
