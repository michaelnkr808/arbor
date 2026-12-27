package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const LeadPromptCopyFile = "lead-prompt.md"

func (w *Workspace) LeadPromptCopyPath() string { return filepath.Join(w.home, LeadPromptCopyFile) }

func (w *Workspace) CopyLeadPrompt(src string) (path string, cut bool, err error) {
	text, cut, err := readLeadPrompt(src)
	if err != nil {
		return "", false, err
	}
	if strings.TrimSpace(text) == "" {
		return "", false, errors.New("the file has no text")
	}
	path = w.LeadPromptCopyPath()
	if samePromptFile(src, path) {
		return path, cut, nil
	}
	if err := writeFileAtomic(path, []byte(text)); err != nil {
		return "", false, fmt.Errorf("copy it into Arbor's home: %w", err)
	}
	return path, cut, nil
}

func LeadPromptHasText(src string) bool {
	text, _, err := readLeadPrompt(src)
	return err == nil && strings.TrimSpace(text) != ""
}

func SamePromptFile(a, b string) bool { return samePromptFile(a, b) }

func LeadPromptLine(path string) string {
	return "First read the file " + path + " to its end: it is your lead prompt, the owner's own rules for a project's lead, and you follow it."
}

func reportToLeadLine(lead string) string {
	return "Your lead is " + lead + ": report your results to it in a short fixed shape: " + ReportShape + "."
}

const (
	PlaceLead       = "lead"
	PlaceSpecialist = "specialist"
	PlaceWorker     = "worker"
	PlaceMember     = "member"
	PlaceTeam       = "team"
)

func (w *Workspace) PlaceOf(projectID, agent string, team bool, pos Positions) (string, error) {
	if projectID == "" || projectID == PersonalID {
		return "", nil
	}
	p, ok, err := w.ProjectByID(projectID)
	if err != nil || !ok {
		return "", err
	}
	if pos.FormerName != "" {
		p = p.withRenamed(pos.FormerName, agent)
	}
	switch {
	case p.Lead == "" && !team:
		if lines, _ := w.briefLinesFor(p, agent, pos); lines == "" {
			return "", nil
		}
		return PlaceTeam, nil
	case p.Lead == "":
		return PlaceTeam, nil
	case SameAgentName(agent, p.Lead):
		return PlaceLead, nil
	case p.specialistFor(agent, pos):
		return PlaceSpecialist, nil
	case p.workerParentFor(agent, pos) != "":
		return PlaceWorker, nil
	}
	return PlaceMember, nil
}

const toldSuffix = ".told"

type toldPlace struct {
	Place      string    `json:"place"`
	LeadPrompt bool      `json:"lead_prompt,omitempty"`
	Telling    time.Time `json:"telling,omitzero"`
}

func (w *Workspace) toldPath(projectID, agent string) string {
	return w.BriefPromptPath(projectID, sessionName(agent)) + toldSuffix
}

func (w *Workspace) ToldPlace(projectID, agent string) (place string, leadPrompt, noted bool) {
	t, noted := w.readTold(projectID, agent)
	return t.Place, t.LeadPrompt, noted
}

func (w *Workspace) readTold(projectID, agent string) (t toldPlace, noted bool) {
	data, err := os.ReadFile(w.toldPath(projectID, agent))
	if err != nil {
		return toldPlace{}, !errors.Is(err, os.ErrNotExist)
	}
	if json.Unmarshal(data, &t) != nil {
		return toldPlace{}, true
	}
	return t, true
}

func PlaceIn(lines, lead string) string {
	for _, l := range []struct{ start, place string }{
		{"You are this project's lead and you own its brief at ", PlaceLead},
		{"You are a specialist in ", PlaceSpecialist},
		{"You are a worker in ", PlaceWorker},
	} {
		if strings.HasPrefix(lines, l.start) {
			return l.place
		}
	}
	if strings.HasPrefix(lines, "This project has a shared brief at ") {
		if strings.Contains(lines, "kept by the project lead ("+lead+")") {
			return PlaceMember
		}
		return ""
	}
	if lines != "" {
		return PlaceTeam
	}
	return ""
}

func (w *Workspace) KeepToldPlace(projectID, agent, place string, leadPrompt bool) error {
	return w.writeTold(projectID, agent, toldPlace{Place: place, LeadPrompt: leadPrompt})
}

func (w *Workspace) writeTold(projectID, agent string, t toldPlace) error {
	path := w.toldPath(projectID, agent)
	if err := w.ensureDirInsideHome(filepath.Dir(path)); err != nil {
		return err
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

func (w *Workspace) DropToldPlace(projectID, agent string) {
	_ = os.Remove(w.toldPath(projectID, agent))
}
