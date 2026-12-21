package agentsview

import (
	"strconv"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type startedProcess struct {
	pane string
	pid  int
}

type rulesLeftNote struct {
	name, why string
}

func (m *State) holdRulesLeft(pane string, pid int, why string) {
	if why == "" || pid <= 0 {
		return
	}
	m.roles.mu.Lock()
	defer m.roles.mu.Unlock()
	if m.roles.rulesHeld == nil {
		m.roles.rulesHeld = map[startedProcess]string{}
	}
	m.roles.rulesHeld[startedProcess{pane, pid}] = why
}

func (m *State) settleRulesLeft(name, pane string, pid int) {
	m.roles.mu.Lock()
	defer m.roles.mu.Unlock()
	key := startedProcess{pane, pid}
	why, ok := m.roles.rulesHeld[key]
	if !ok {
		return
	}
	delete(m.roles.rulesHeld, key)
	if name == "" {
		name = "process " + strconv.Itoa(pid)
	}
	m.roles.rulesReady = append(m.roles.rulesReady, rulesLeftNote{name: name, why: why})
}

func (m *State) showRulesLeft() {
	m.roles.mu.Lock()
	ready := m.roles.rulesReady
	m.roles.rulesReady = nil
	m.roles.mu.Unlock()
	notice := m.host.Notice()
	for _, r := range ready {
		notice = workspace.WithRulesLeft(notice, common.CleanLine(r.name, common.MaxTitleRunes), r.why)
	}
	if len(ready) > 0 {
		m.host.SetNotice(notice)
	}
}
