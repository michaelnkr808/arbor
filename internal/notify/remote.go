package notify

import "sync"

type RemoteAgent struct {
	ID       string
	Name     string
	NeedsYou bool
}

type RemoteEvent struct {
	Machine string
	ID      string
	Name    string
}

func (e RemoteEvent) Text() string {
	return e.Name + " needs you on " + e.Machine
}

type RemoteWatch struct {
	mu   sync.Mutex
	last map[string]map[string]bool
}

func NewRemoteWatch() *RemoteWatch {
	return &RemoteWatch{last: map[string]map[string]bool{}}
}

func (w *RemoteWatch) Observe(machine string, live bool, agents []RemoteAgent) []RemoteEvent {
	if !live {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	prev, known := w.last[machine]
	now := make(map[string]bool, len(agents))
	var events []RemoteEvent
	for _, a := range agents {
		if !a.NeedsYou {
			continue
		}
		now[a.ID] = true
		if known && !prev[a.ID] {
			events = append(events, RemoteEvent{Machine: machine, ID: a.ID, Name: a.Name})
		}
	}
	w.last[machine] = now
	return events
}

func (w *RemoteWatch) Forget(keep map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for name := range w.last {
		if !keep[name] {
			delete(w.last, name)
		}
	}
}
