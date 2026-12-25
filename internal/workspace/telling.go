package workspace

import "time"

func (w *Workspace) Telling(projectID, agent string) (at time.Time, waits bool) {
	t, _ := w.readTold(projectID, agent)
	return t.Telling, !t.Telling.IsZero()
}

func (w *Workspace) KeepTelling(projectID, agent, place string, leadPrompt bool, at time.Time) error {
	return w.writeTold(projectID, agent, toldPlace{Place: place, LeadPrompt: leadPrompt, Telling: at.UTC()})
}

func (w *Workspace) ToldArrived(projectID, agent string) {
	if t, _ := w.readTold(projectID, agent); !t.Telling.IsZero() {
		_ = w.KeepToldPlace(projectID, agent, t.Place, t.LeadPrompt)
	}
}
