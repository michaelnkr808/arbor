package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
)

// This file is where the shell meets machines (internal/machines): the other
// computers whose agents the list shows. It holds the fleet of clients, the
// palette words that save and remove machines, and :machines, which says how
// each is doing.

// machinesFields is the Model's part for machines (embedded there).
type machinesFields struct {
	// fleet runs one client per saved machine; nil in tests
	// that do not set one.
	fleet *machines.Fleet
}

// EnableMachines gives the model the fleet: it starts watching the machines
// saved in Arbor's home, and the list reads their latest statuses. A saved
// list that can't be read is said in a notice, and nothing is watched.
func (m *Model) EnableMachines(f *machines.Fleet) {
	m.fleet = f
	m.agents.EnableMachines(f.Statuses)
	list, err := machines.Load(m.machinesPath())
	if err != nil {
		m.AddNotice("Machines: " + common.CleanLine(err.Error(), 120))
		return
	}
	m.watchMachines(list)
}

func (m *Model) watchMachines(list []machines.Machine) {
	m.fleet.Set(list)
	m.agents.SyncRemote()
}

func (m *Model) takeMachines() {
	if m.fleet == nil {
		return
	}
	list, err := machines.Load(m.machinesPath())
	if err != nil || slices.Equal(list, m.fleet.Machines()) {
		return
	}
	m.watchMachines(list)
}

// machinesQuit stops every client: ssh is killed, nothing is left running.
func (m *Model) machinesQuit() {
	if m.fleet != nil {
		m.fleet.Stop()
	}
}

// StopMachines is machinesQuit for main, on every way out (a hangup too).
func (m *Model) StopMachines() { m.machinesQuit() }

// machinesPath is machines.json in Arbor's home.
func (m *Model) machinesPath() string { return filepath.Join(m.ws.Home(), machines.FileName) }

// machinesRefusal says why the machine words can't work here, or "".
func (m *Model) machinesRefusal() string {
	if m.fleet == nil {
		return "Machines are not available here"
	}
	return ""
}

// commandMachine is ":machine add NAME DEST [ARBOR-PATH]" and ":machine
// remove NAME". The path is the rest of the line, so it may hold spaces.
func (m *Model) commandMachine(arg string) {
	if why := m.machinesRefusal(); why != "" {
		m.notice = why
		return
	}
	const usage = "Usage: :machine add NAME DEST [ARBOR-PATH], or :machine remove NAME"
	verb, rest, _ := strings.Cut(strings.TrimSpace(arg), " ")
	rest = strings.TrimSpace(rest)
	switch verb {
	case "add":
		name, rest, _ := strings.Cut(rest, " ")
		dest, path, _ := strings.Cut(strings.TrimSpace(rest), " ")
		if name == "" || dest == "" {
			m.notice = usage
			return
		}
		mc := machines.Machine{Name: name, Dest: dest, Arbor: strings.TrimSpace(path)}
		var refused error
		next, err := machines.Change(m.machinesPath(), func(list []machines.Machine) ([]machines.Machine, error) {
			var next []machines.Machine
			next, refused = machines.Added(list, mc)
			return next, refused
		})
		switch {
		case refused != nil:
			m.notice = "Can't save that machine: " + common.CleanLine(refused.Error(), 120)
			return
		case err != nil:
			m.notice = "Couldn't save the machines: " + common.CleanLine(err.Error(), 120)
			return
		}
		m.watchMachines(next)
		m.notice = "Saved " + name + "; connecting to " + common.CleanLine(dest, 60) + " (its agents show at the end of the list)"
	case "remove":
		if rest == "" || strings.Contains(rest, " ") {
			m.notice = usage
			return
		}
		errNone := errors.New("no such machine")
		next, err := machines.Change(m.machinesPath(), func(list []machines.Machine) ([]machines.Machine, error) {
			next, found := machines.Removed(list, rest)
			if !found {
				return nil, errNone
			}
			return next, nil
		})
		switch {
		case errors.Is(err, errNone):
			m.notice = "No machine is called " + common.CleanLine(rest, 30) + " (:machines lists them)"
			return
		case err != nil:
			m.notice = "Couldn't save the machines: " + common.CleanLine(err.Error(), 120)
			return
		}
		m.watchMachines(next)
		m.notice = "Removed " + rest + "; Arbor no longer connects to it"
	default:
		m.notice = usage
	}
}
