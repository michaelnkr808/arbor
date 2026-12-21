package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func (m *State) takenAs(self tracking.NameHolder, own ...string) func(string) bool {
	home := ""
	if ws := m.host.Workspace(); ws != nil {
		home = ws.Home()
	}
	book, sure := nameBook(&m.agents.restore.names, home)
	if !sure {
		return nil
	}
	return func(name string) bool {
		for _, o := range own {
			if o != "" && o == name {
				if self != (tracking.NameHolder{}) {
					return !book.Free(name, self)
				}
				return !book.FreeAgain(name)
			}
		}
		return !book.Free(name, tracking.NameHolder{})
	}
}

func (m *State) givenNames(o *tmuxdesk.StartOptions, requested string) {
	o.Taken = m.takenAs(tracking.NameHolder{})
	o.Asked = requested
	if o.Name != requested {
		o.SeriesOf = requested
	}
}

func (m *State) givenNamesAgain(o *tmuxdesk.StartOptions, asked string, self tracking.NameHolder) {
	named := o.Name
	if o.Again != "" {
		named = o.Again
	}
	o.SeriesOf = tmuxdesk.ClashPlainName(named, asked)
	o.Asked = asked
	o.Taken = m.takenAs(self, o.Name, o.Again)
}
