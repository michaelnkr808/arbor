package settingsview

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Notifications tab of the Settings page.
//
// The idea in plain words: two things about the bell and the desktop
// notifications are kept in notify.json: whether they are on at all, and the
// agents you muted. This tab shows both. The first row is the on/off switch;
// each row under it is a muted agent, and d on it lets that agent make noise
// again. (An agent is muted from the Agents view; the tab is where you undo it.)
//
// The file belongs to the project (Host.Workspace), and the live notifier
// belongs to the Agents state, so after a change the tab asks the shell to
// make the notifier read the file again (Host.ReloadNotifyConfig).

// notifyTab is the tab's state: the last notify.json that was read.
type notifyTab struct {
	cfg workspace.NotifyConfig
	err string // why notify.json could not be read, "" when it could
}

// reloadNotifyTab reads notify.json again. A damaged file shows its error and
// the defaults, and is left alone.
func (s *State) reloadNotifyTab(h Host) {
	tab := &s.page.notif
	tab.err = ""
	cfg, err := h.Workspace().LoadNotify()
	tab.cfg = cfg
	if err != nil {
		tab.err = err.Error()
	}
}

// The fixed rows at the top of the tab, before the muted agents. Another kind
// of notice gets its own row the same way: a constant, a row in notifyRows, a
// case in notifyDetail and one in toggleNotice.
const (
	_               = iota // row 0 is the master switch
	notifyRowQuiet         // notices for an agent that went quiet
	notifyFixedRows        // not a row: how many there are
)

// notifyCount is the number of rows: the fixed ones, then one per muted agent.
func (s *State) notifyCount() int { return notifyFixedRows + len(s.page.notif.cfg.Muted) }

// onOff is "on" or "off".
func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// notifyRows are the tab's rows as drawn.
func (s *State) notifyRows() []ui.SettingsRow {
	cfg := s.page.notif.cfg
	rows := []ui.SettingsRow{
		{Text: "Enabled: " + onOff(cfg.Enabled)},
		{Text: "Quiet notices: " + onOff(cfg.QuietNotices)},
	}
	for _, name := range cfg.Muted {
		rows = append(rows, ui.SettingsRow{Text: "Muted: " + name})
	}
	return rows
}

// notifyDetail is the right pane for the selected row.
func (s *State) notifyDetail() ui.SettingsDetail {
	tab := s.page.notif
	at := common.ClampTo(*s.page.cursor(), s.notifyCount())
	if at == notifyRowQuiet {
		d := ui.SettingsDetail{
			Title:   "Quiet notices",
			Value:   onOff(tab.cfg.QuietNotices),
			Explain: "When a working agent's screen has not changed for the time set under Settings, General, Quiet, Arbor sends one notification: the agent's name and how long it has been quiet. Turning this off keeps the quiet mark on the row and stops only the notification. It does nothing while Enabled is off.",
			Keys:    "␣ or ↵ turns it on or off",
		}
		if tab.err != "" {
			d.Problem = "notify.json could not be read: " + tab.err
		}
		return d
	}
	if at < notifyFixedRows {
		d := ui.SettingsDetail{
			Title:   "Notifications",
			Value:   onOff(tab.cfg.Enabled),
			Explain: "When an agent starts needing you, or finishes, Arbor rings the terminal bell and posts a desktop notification, so you hear about it from another workspace. Only the agent's name is sent. Turning this off silences both.",
			Keys:    "␣ or ↵ turns it on or off",
		}
		if len(tab.cfg.Muted) == 0 {
			d.Extra = []string{"No agent is muted."}
		}
		if tab.err != "" {
			d.Problem = "notify.json could not be read: " + tab.err
		}
		return d
	}
	name := tab.cfg.Muted[at-notifyFixedRows]
	return ui.SettingsDetail{
		Title:   "Muted: " + name,
		Explain: "This agent makes no bell and no notification. It still shows its state in the Agents view.",
		Keys:    "d unmutes it",
	}
}

// handleNotifyKey handles a key on the Notifications tab. It returns false for
// a key that is not one of the tab's.
func (s *State) handleNotifyKey(h Host, msg tea.KeyMsg) bool {
	page := &s.page
	at := common.ClampTo(*page.cursor(), s.notifyCount())
	switch msg.String() {
	case "enter", " ":
		if at < notifyFixedRows {
			s.toggleNotice(h, at)
		} else {
			h.Notice("Press d to unmute it")
		}
	case "d":
		if at < notifyFixedRows {
			h.Notice("Select a muted agent to unmute it")
		} else {
			s.unmute(h, page.notif.cfg.Muted[at-notifyFixedRows])
		}
	default:
		return false
	}
	return true
}

// toggleNotice flips the switch of one fixed row in notify.json.
func (s *State) toggleNotice(h Host, row int) {
	switch row {
	case notifyRowQuiet:
		s.toggleNotifyField(h, "Quiet notices", func(c *workspace.NotifyConfig) *bool { return &c.QuietNotices })
	default:
		s.toggleNotifyField(h, "Notifications", func(c *workspace.NotifyConfig) *bool { return &c.Enabled })
	}
}

// toggleNotifyField flips one on/off field of notify.json and says so.
func (s *State) toggleNotifyField(h Host, what string, field func(*workspace.NotifyConfig) *bool) {
	// Read, flipped and saved under notify.json's lock, so a mute another
	// window adds meanwhile is kept.
	cfg, err := h.Workspace().UpdateNotify(func(c *workspace.NotifyConfig) {
		flag := field(c)
		*flag = !*flag
	})
	if err != nil {
		h.Notice("Could not save notify.json: " + err.Error())
		return
	}
	flag := field(&cfg)
	s.reloadNotifyTab(h)
	h.ReloadNotifyConfig() // the live notifier follows at once
	h.Notice(what + " " + onOff(*flag))
}

// unmute lets a muted agent make noise again.
func (s *State) unmute(h Host, name string) {
	if _, err := h.Workspace().SetMuted(name, false); err != nil {
		h.Notice("Could not save notify.json: " + err.Error())
		return
	}
	s.reloadNotifyTab(h)
	h.ReloadNotifyConfig()
	*s.page.cursor() = common.ClampTo(*s.page.cursor(), s.notifyCount())
	h.Notice("Unmuted " + common.CleanLine(name, 30))
}
