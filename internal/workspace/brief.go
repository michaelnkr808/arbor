package workspace

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The project brief, in plain words: one short file per project that says
// where the project stands (goal, what is decided, what is in flight, open
// questions). The project's lead keeps it; every other agent in the project is
// told to read it when it starts. Arbor only creates the empty template and
// adds two lines to each agent's prompt; it never writes the brief's content.
//
// Everything here lives inside Arbor's home: the lead's name in projects.json,
// the brief at projects/<id>/brief.md, and one composed prompt file per agent
// at projects/<id>/prompts/<name>-<hash>.md.

// BriefTemplate is what a new brief starts as: the headings, and under
// "Rules for the lead" the default rulebook (DefaultLeadRules), which the
// owner may change. An existing brief is never rewritten to add it.
const BriefTemplate = `# Brief

## Goal

## Decided

## In flight (who is doing what)

## Open questions

## Rules for the lead

` + DefaultLeadRules + "\n"

// BriefPath is where a project's brief lives (it may not exist yet).
func (w *Workspace) BriefPath(projectID string) string {
	return filepath.Join(w.projectDir(projectID), "brief.md")
}

// ProjectByID looks a stored project up by id. Personal is returned too.
func (w *Workspace) ProjectByID(id string) (Project, bool, error) {
	if id == PersonalID {
		return personal, true, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return Project{}, false, err
	}
	for _, p := range stored {
		if p.ID == id {
			return p, true, nil
		}
	}
	return Project{}, false, nil
}

// SetProjectLead makes the named agent the project's lead (replacing any
// earlier one) and creates the brief from its template if there is none yet.
// The name is the agent's own name, so it survives a restart. Personal has no
// folder to share and can't have a lead.
// An agent that was one of the project's specialists stops being one: an
// agent has one position.
func (w *Workspace) SetProjectLead(projectID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("the lead needs a name")
	}
	err := w.updateProject(projectID, func(p *Project) {
		p.Lead = name
		p.Specialists = withoutName(p.Specialists, name)
	})
	if err != nil {
		return err
	}
	return w.EnsureBrief(projectID)
}

// ClearProjectLead takes the lead off a project. The brief stays where it is,
// so a later lead picks it up. Nothing is added to agents' prompts from then on.
func (w *Workspace) ClearProjectLead(projectID string) error {
	return w.updateProject(projectID, func(p *Project) { p.Lead = "" })
}

// EnsureBrief creates the brief from the template when the file is missing. An
// existing file is never touched.
func (w *Workspace) EnsureBrief(projectID string) error {
	dir := w.projectDir(projectID)
	if err := w.checkDirInsideHome(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("create folder %s: %w", dir, err)
	}
	f, err := os.OpenFile(w.BriefPath(projectID), os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create the brief: %w", err)
	}
	_, werr := f.WriteString(BriefTemplate)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// Brief is a project's brief as read from disk.
type Brief struct {
	Text    string
	Written bool      // false when the file is missing or holds only the template's headings
	Mod     time.Time // when the file last changed; zero when it does not exist
}

// maxBriefRead caps how much of the file is read for display.
const maxBriefRead = 64 << 10

// ReadBrief reads the project's brief. A missing file is not an error: it
// gives an empty, unwritten Brief.
func (w *Workspace) ReadBrief(projectID string) (Brief, error) {
	path := w.BriefPath(projectID)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Brief{}, nil
	}
	if err != nil {
		return Brief{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Brief{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBriefRead))
	if err != nil {
		return Brief{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return Brief{Text: text, Written: briefHasContent(text), Mod: info.ModTime()}, nil
}

// briefHasContent is true when some line is neither blank nor a heading, nor
// the template's own default rules for the lead.
func briefHasContent(text string) bool {
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") && l != DefaultLeadRules {
			return true
		}
	}
	return false
}

// SameAgentName compares two agent names the way tmux session names are made
// (a "." ":" or space becomes "-"), so a lead set from a row still matches the
// session Arbor starts under that name.
func SameAgentName(a, b string) bool { return sessionName(a) == sessionName(b) }

func sessionName(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '.' || r == ':' || r == ' ' {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
}

// BriefLines are the lines added to an agent's prompt in a project with a
// lead: the lead owns the brief, everyone else reads it.
func BriefLines(path, lead string, isLead bool) string {
	if isLead {
		return "You are this project's lead and you own its brief at " + path + ". " +
			"Keep it current and short (aim for under 40 lines): the goal, what's decided, what's in flight and who is doing what, open questions. " +
			"Update it whenever plans change or a handoff lands. The other agents in this project read it when they start."
	}
	return "This project has a shared brief at " + path + ", kept by the project lead (" + lead + "). " +
		"Read it before you start and when you pick up new work. " +
		"Send anything the lead should add to the lead; don't edit the brief yourself."
}

func briefToolLine(tool string) string {
	if tool == "" {
		return ""
	}
	return " Change it only with the " + tool + " tool, giving it the whole new text: you can't write that file yourself, by an edit or from your shell. " +
		"If you don't have that tool, ask the owner to turn on Arbor's own tools in Settings and start you again."
}

// BriefPromptPath is where one agent's composed prompt file goes.
func (w *Workspace) BriefPromptPath(projectID, agent string) string {
	sum := sha1.Sum([]byte(agent))
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '_'
	}, sessionName(agent))
	if len(clean) > 40 {
		clean = clean[:40]
	}
	return filepath.Join(w.projectDir(projectID), "prompts", clean+"-"+hex.EncodeToString(sum[:3])+".md")
}

// ParentBriefLine is the line added to the prompt of an agent in a project
// that sits inside a bigger one whose lead keeps a brief: read it for the
// bigger picture, don't edit it, send additions to that lead.
func ParentBriefLine(path, parent, lead string) string {
	return "This project sits inside " + parent + ", whose brief at " + path + " is the bigger picture this project is part of. " +
		"Read it too; it is read-only for you. Send anything that belongs in it to " + parent + "'s lead (" + lead + ")."
}

// ChildBrief is one project inside a lead's project, for ChildBriefLines.
type ChildBrief struct {
	Name, Path, Lead string // Lead is "" when the child has no lead
}

// ChildBriefLines are the lines a parent project's lead gets about the
// projects inside its own: each one's brief, and who keeps it.
func ChildBriefLines(children []ChildBrief) string {
	if len(children) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("These projects sit inside yours, each with its own brief. Those briefs are kept by the children's leads and are read-only for you; send changes to their leads:")
	for _, c := range children {
		b.WriteString("\n- " + c.Name + ": " + c.Path)
		if c.Lead != "" {
			b.WriteString(" (lead: " + c.Lead + ")")
		} else {
			b.WriteString(" (no lead yet)")
		}
	}
	return b.String()
}

// briefLinesFor is every brief line an agent starting in the project gets:
// the project's own (when it has a lead), the list of the projects inside it
// (for its lead), then one line for each enclosing project with a lead,
// nearest first. "" when there is nothing to add. A family that can't be
// worked out only leaves out the group's lines.
//
// The project's own line depends on the agent's position: the lead gets the
// owner's brief line and its position lines (LeadPositionLines), a specialist
// its own (SpecialistLines), anyone else the reader's line.
func (w *Workspace) briefLinesFor(p Project, agent string, pos Positions) (string, []string) {
	var parts, ensure []string
	family, _ := w.FamilyOf(p.ID)
	if p.Lead != "" {
		isLead := SameAgentName(agent, p.Lead)
		switch {
		case isLead:
			parts = append(parts, BriefLines(w.BriefPath(p.ID), p.Lead, true)+briefToolLine(pos.BriefTool))
			var specialists []string
			for _, s := range p.Specialists {
				if !SameAgentName(s, p.Lead) {
					specialists = append(specialists, s)
				}
			}
			// A brief not made yet is made from the template, which has the section.
			brief, _ := w.ReadBrief(p.ID)
			hasRules := brief.Mod.IsZero() || HasLeadRules(brief.Text)
			parts = append(parts, LeadPositionLines(w.TeamPath(p.ID), specialists, w.Crafts(), hasRules, arborExecutable()))
			if saved := w.savedWorkerLines(); saved != "" && arborExecutable() != "" {
				parts = append(parts, saved)
			}
		case p.specialistFor(agent, pos):
			parts = append(parts, SpecialistLines(p.Name, w.BriefPath(p.ID), w.TeamPath(p.ID)))
			if ask := WorkerAskLines(arborExecutable()); ask != "" {
				parts = append(parts, ask)
				if saved := w.savedWorkerLines(); saved != "" {
					parts = append(parts, saved)
				}
			}
		case p.workerParentFor(agent, pos) != "":
			parts = append(parts, WorkerLines(p.Name, p.workerParentFor(agent, pos), w.BriefPath(p.ID), w.TeamPath(p.ID), arborExecutable()))
		default:
			parts = append(parts, BriefLines(w.BriefPath(p.ID), p.Lead, false)+" "+reportToLeadLine(p.Lead))
		}
		ensure = append(ensure, p.ID)
		if isLead {
			var children []ChildBrief
			for _, c := range family.Children {
				children = append(children, ChildBrief{Name: c.Name, Path: w.BriefPath(c.ID), Lead: c.Lead})
			}
			if lines := ChildBriefLines(children); lines != "" {
				parts = append(parts, lines)
			}
		}
	}
	for _, a := range family.Ancestors {
		if a.Lead == "" {
			continue
		}
		parts = append(parts, ParentBriefLine(w.BriefPath(a.ID), a.Name, a.Lead))
		ensure = append(ensure, a.ID)
	}
	return strings.Join(parts, "\n\n"), ensure
}

// ComposeBriefPrompt builds the prompt file for an agent about to start in the
// project: the role's prompt (basePath, "" for none) followed by the brief
// lines: the project's own when it has a lead, and one for each project it
// sits inside that has a lead. It returns the new file's path and true. When
// there is nothing to add it changes nothing: it returns basePath and false.
// The file is rewritten on every start, so a change of lead, or a project
// added around this one, shows up. It adds no team lines (ComposeAgentPrompt).
func (w *Workspace) ComposeBriefPrompt(projectID, agent, basePath string) (string, bool, error) {
	return w.ComposeAgentPrompt(projectID, agent, basePath, false)
}

// ComposeAgentPrompt is ComposeBriefPrompt with, when team is true, the team
// lines (TeamLines) after the brief lines: every agent in a real project gets
// them, with or without a lead, alone or not. The team file is made from its
// placeholder when it is missing, so the path the lines name exists.
func (w *Workspace) ComposeAgentPrompt(projectID, agent, basePath string, team bool) (string, bool, error) {
	return w.ComposeAgentPromptWith(projectID, agent, basePath, team, Positions{})
}

// ComposeAgentPromptWith is ComposeAgentPrompt with what the position lines
// need from the view (Positions). The lead also gets the lead prompt's text
// after its identity's, unless that identity already uses the same file; a
// specialist or anyone else never gets it. A lead prompt that can't be read
// is left out: an agent must never fail to start because of it.
func (w *Workspace) ComposeAgentPromptWith(projectID, agent, basePath string, team bool, pos Positions) (string, bool, error) {
	if projectID == "" || projectID == PersonalID && pos.Handover == "" {
		return basePath, false, nil
	}
	p, ok, err := w.ProjectByID(projectID)
	if err != nil || !ok {
		return basePath, false, err
	}
	if projectID == PersonalID {
		p, team = Project{ID: PersonalID}, false
	}
	if pos.FormerName != "" {
		// A restart gave the agent its plain name back: the position it held
		// under the name it had is its own (CarryPositions saves the move once
		// it runs under the new name).
		p = p.withRenamed(pos.FormerName, agent)
	}
	// One answer to "is this agent a specialist for this start" for the whole
	// compose, so a first start composes what a later restart composes.
	specialist := p.specialistFor(agent, pos)
	lines, ensure := w.briefLinesFor(p, agent, pos)
	if team {
		if lines != "" {
			lines += "\n\n"
		}
		lines += TeamLines(w.TeamPath(p.ID), sessionName(agent))
	}
	if pos.Handover != "" {
		lines = strings.TrimSpace(lines + "\n\n" + pos.Handover)
	}
	// The identity file: the one handed over, traced back from a composed
	// prompt to the file it was made from; with none handed, the one this
	// conversation was last started with (pos.Kept).
	given := basePath
	basePath = w.originalPrompt(basePath)
	if basePath == "" && pos.Kept.Source != "" {
		basePath = pos.Kept.Source
	}
	if lines == "" && basePath == given && pos.Rules == "" {
		return given, false, nil // nothing to add, nothing traced back
	}
	fromKept := pos.Kept.Source != "" && filepath.Clean(pos.Kept.Source) == filepath.Clean(basePath)
	var base string
	keptText := false // base is the kept text: the file itself is gone
	if basePath != "" {
		data, err := os.ReadFile(basePath)
		switch {
		case err == nil:
			base = string(data)
		case fromKept:
			base, keptText = pos.Kept.Text, true
		default:
			return basePath, false, fmt.Errorf("read the prompt file %s: %w", basePath, err)
		}
	}
	if fromKept && pos.IdentityPrompt == "" {
		pos.IdentityPrompt, pos.IdentityBody = pos.Kept.IdentityPrompt, pos.Kept.IdentityBody
	}
	if lines == "" && !keptText && pos.Rules == "" {
		// No lines now: the identity file itself, never a composed prompt
		// whose old position lines would go out again.
		return basePath, true, nil
	}
	// The identity loads the lead prompt itself: as its prompt file, or as the
	// prompt_file of a variant (whose copy holds that text and its own lines).
	loadsLead := pos.LeadPrompt != "" && (samePromptFile(pos.LeadPrompt, pos.IdentityPrompt) || samePromptFile(pos.LeadPrompt, basePath) ||
		(keptText && filepath.Clean(pos.LeadPrompt) == filepath.Clean(basePath)))
	if keptText && loadsLead && pos.IdentityBody != "" && !specialist {
		// The kept text holds the lead prompt as it was then: the identity's own
		// lines after the lead prompt as it is now.
		if text, err := pos.readLeadPrompt(); err == nil {
			base = CombinePrompt(text, pos.IdentityBody)
		}
	}
	switch {
	case p.Lead != "" && SameAgentName(agent, p.Lead):
		if pos.LeadPrompt != "" && !loadsLead {
			if text, err := pos.readLeadPrompt(); err == nil {
				base = CombinePrompt(base, text)
			}
		}
	case specialist && loadsLead:
		// Position wins over identity: a specialist started with the Lead
		// identity (or a variant of it) keeps only the identity's own lines.
		base = pos.IdentityBody
	}
	path := w.BriefPromptPath(projectID, agent)
	if err := w.checkDirInsideHome(filepath.Dir(path)); err != nil {
		return basePath, false, err
	}
	for _, id := range ensure {
		if err := w.EnsureBrief(id); err != nil {
			return basePath, false, err
		}
	}
	// The lead's and a specialist's lines point at the team file, so it must
	// exist whenever they are written, team lines or not.
	inPosition := p.Lead != "" && (SameAgentName(agent, p.Lead) || specialist || p.workerParentFor(agent, pos) != "")
	if team || inPosition {
		if err := w.EnsureTeam(p.ID); err != nil {
			return basePath, false, err
		}
	}
	// Remember where the role text came from, so a later compose that is handed
	// this file (an agent launched with it, then restarted) starts again from the
	// original instead of piling the brief lines on top of themselves. The note
	// is written first: a composed file then never exists without it (a note
	// whose prompt write failed is harmless, as the prompt is always made again
	// from the note).
	if err := writeFileAtomic(path+sourceSuffix, []byte(basePath)); err != nil {
		return basePath, false, err
	}
	composed := ""
	if strings.TrimSpace(base) != "" || strings.TrimSpace(lines) != "" || pos.Rules == "" {
		composed = CombinePrompt(base, lines)
	}
	if err := writeFileAtomic(path, []byte(withRules(pos.Rules, composed))); err != nil {
		return basePath, false, err
	}
	return path, true, nil
}

// sourceSuffix names the note kept beside a composed prompt file: the path of
// the role prompt it was made from ("" for none).
const sourceSuffix = ".source"

func PromptSourceOf(path string) string { return path + sourceSuffix }

// OriginalPrompt is originalPrompt for the view: the role prompt a composed
// prompt file was made from, or the path as it is.
func (w *Workspace) OriginalPrompt(path string) string { return w.originalPrompt(path) }

// originalPrompt maps one of Arbor's composed prompt files (under
// projects/<id>/prompts/) back to the role prompt it was made from. Any other
// path, or a composed file with no note, is returned as it is.
func (w *Workspace) originalPrompt(path string) string {
	if path == "" || !strings.HasSuffix(path, ".md") {
		return path
	}
	root := filepath.Join(w.home, "projects") + string(filepath.Separator)
	clean := filepath.Clean(path)
	if !strings.HasPrefix(clean, root) || filepath.Base(filepath.Dir(clean)) != "prompts" {
		return path
	}
	data, err := os.ReadFile(clean + sourceSuffix)
	if err != nil {
		return path
	}
	return strings.TrimSpace(string(data))
}

// ---- positions: lead, specialist, everyone else ----
//
// The idea in plain words: a project has at most one lead, the agent the
// owner talks to, and any number of specialists under it (an experiment
// agent, a literature agent, ...). A specialist runs its own workers for its
// identity, takes direction from the lead and reports to it; the owner can still
// talk to it directly. An identity file says only what an agent is good at;
// where it sits comes from here, and the position lines below are added to
// its prompt at every start, resume, restore and restart.

// DefaultLeadRules is the rulebook a lead follows when its brief has no
// "## Rules for the lead" section of its own; BriefTemplate starts with it.
const DefaultLeadRules = "You decide how to split the work, fix things inside the plan, and retry. " +
	"Open pull requests, and never merge one without the owner's OK. " +
	"Ask the owner first about scope changes, anything that costs money, and deleting data."

// rulesHeading is the brief's section the lead's own rules are in.
const rulesHeading = "## Rules for the lead"

// HasLeadRules reports whether a brief has its own "## Rules for the lead"
// section (the heading on a line of its own, whatever follows it).
func HasLeadRules(brief string) bool {
	for _, l := range strings.Split(strings.ReplaceAll(brief, "\r\n", "\n"), "\n") {
		if strings.EqualFold(strings.TrimSpace(l), rulesHeading) {
			return true
		}
	}
	return false
}

// ReportShape is how workers and specialists report back to the lead.
const ReportShape = "DONE or BLOCKED, what changed, the check output, where the files are; at most about ten lines"

// IsSpecialist reports whether the named agent is one of the project's
// specialists. A project without a lead has none.
func (p Project) IsSpecialist(name string) bool {
	if p.Lead == "" || SameAgentName(name, p.Lead) {
		return false
	}
	for _, s := range p.Specialists {
		if SameAgentName(s, name) {
			return true
		}
	}
	return false
}

// withoutName is names without the ones that are the same agent as name.
func withoutName(names []string, name string) []string {
	var kept []string
	for _, n := range names {
		if !SameAgentName(n, name) {
			kept = append(kept, n)
		}
	}
	return kept
}

// ErrLeadChanged is SwapProjectLead's refusal when the project's lead is no
// longer the one the owner was asked about.
var ErrLeadChanged = errors.New("the lead changed since you were asked")

// SwapProjectLead makes the named agent the lead and the old lead one of the
// project's specialists, in one save. expectOld is the lead the owner was
// asked about ("" for none): when the stored lead is another agent by now
// (another Arbor window changed it), nothing changes and the error is
// ErrLeadChanged.
func (w *Workspace) SwapProjectLead(projectID, name, expectOld string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("the lead needs a name")
	}
	changed := false
	err := w.updateProject(projectID, func(p *Project) {
		old := p.Lead
		if old != expectOld && !(old != "" && expectOld != "" && SameAgentName(old, expectOld)) {
			changed = true
			return
		}
		p.Lead = name
		p.Specialists = withoutName(p.Specialists, name)
		if old != "" && !SameAgentName(old, name) {
			p.Specialists = append(withoutName(p.Specialists, old), old)
		}
	})
	if err != nil {
		return err
	}
	if changed {
		return ErrLeadChanged
	}
	return w.EnsureBrief(projectID)
}

// AddSpecialist marks the named agent a specialist of the project. It is
// refused when the project has no lead or the agent is its lead; marking a
// specialist again changes nothing.
func (w *Workspace) AddSpecialist(projectID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("the specialist needs a name")
	}
	var refused error
	err := w.updateProject(projectID, func(p *Project) {
		switch {
		case p.Lead == "":
			refused = errors.New(p.Name + " has no lead; make one agent its lead first (:lead)")
		case SameAgentName(name, p.Lead):
			refused = errors.New(name + " is the lead of " + p.Name)
		case !p.IsSpecialist(name):
			p.Specialists = append(p.Specialists, name)
		}
	})
	if refused != nil {
		return refused
	}
	return err
}

// RemoveSpecialist takes the named agent off the project's specialists.
func (w *Workspace) RemoveSpecialist(projectID, name string) error {
	var refused error
	err := w.updateProject(projectID, func(p *Project) {
		kept := withoutName(p.Specialists, name)
		if len(kept) == len(p.Specialists) {
			refused = errors.New(name + " is not a specialist of " + p.Name)
			return
		}
		p.Specialists = kept
	})
	if refused != nil {
		return refused
	}
	return err
}

// Positions is what the view knows that the position lines need and the
// workspace does not: the lead prompt and the identity's own prompt file.
// It holds no message names: those change whenever an agent restarts, and the
// prompt is composed only at a start, so the position lines point at the team
// file instead.
type Positions struct {
	// LeadPrompt is the lead prompt file (the "Lead prompt" setting), with ~
	// expanded; "" adds none. Arbor only reads it.
	LeadPrompt string
	// IdentityPrompt is the prompt_file of the agent's identity, with ~
	// expanded, "" when it has none or it is not known: when it is the lead
	// prompt itself, the lead prompt is not added a second time, and a
	// specialist gets IdentityBody in its place.
	IdentityPrompt string
	// IdentityBody is the identity's own lines (the body of a variant that
	// also names a prompt_file), "" for none.
	IdentityBody string
	// FormerName is the name the agent ran under before this start, when a
	// restart or resume gives it its plain name back (name-2 starts as name);
	// "" otherwise. A lead or specialist position held under it counts as this
	// name's.
	FormerName string
	// Kept is the identity this conversation was last started with (the
	// view's record, KeptIdentity), zero for none: used when the start is
	// handed no prompt file, and when the file it is handed traces back to
	// Kept.Source and that file is gone (its text is used then, with the
	// position rules applied again).
	Kept KeptIdentity
	// Specialist says the agent is a specialist of the project although the
	// project does not list it yet: the first start of an approved specialist,
	// which is marked only after it started. Later starts read the mark.
	Specialist    bool
	WorkerOf      string
	Rules         string
	LeadPromptCut *bool
	BriefTool     string
	Handover      string
}

func (pos Positions) readLeadPrompt() (string, error) {
	text, cut, err := readLeadPrompt(pos.LeadPrompt)
	if cut && pos.LeadPromptCut != nil {
		*pos.LeadPromptCut = true
	}
	return text, err
}

// specialistFor says whether the agent is a specialist for this start: marked
// on the project, or the first start of an approved specialist (pos.Specialist),
// which the project lists only once the start worked.
func (p Project) specialistFor(agent string, pos Positions) bool {
	return pos.Specialist || p.IsSpecialist(agent)
}

// withRenamed is the project with the positions held under the name from moved
// to the name to (the same agent, renamed by a restart). A position to holds
// already stays: when to is the lead and from is not, nothing moves (two
// agents can't share the lead's name); a stale entry for to among the
// specialists is folded into the moved one. Worker links follow from as the
// worker or as the parent either way.
func (p Project) withRenamed(from, to string) Project {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == "" || to == "" || SameAgentName(from, to) {
		return p
	}
	p.Workers = workersRenamed(p.Workers, from, to)
	wasLead := p.Lead != "" && SameAgentName(p.Lead, from)
	wasSpecialist := p.IsSpecialist(from)
	switch {
	case !wasLead && !wasSpecialist:
		return p
	case p.Lead != "" && SameAgentName(p.Lead, to):
		return p // to is the lead: from's position is not moved onto it
	}
	if wasLead {
		p.Lead = to
		p.Specialists = withoutName(p.Specialists, to)
		return p
	}
	var moved []string // in place, so the order the owner marked them in stays
	done := false
	for _, s := range p.Specialists {
		switch {
		case !SameAgentName(s, from) && !SameAgentName(s, to):
			moved = append(moved, s)
		case !done:
			moved, done = append(moved, to), true
		}
	}
	p.Specialists = moved
	return p
}

// CarryPositions moves the lead or specialist position held under the name
// from to the name to, after a restart started that agent under the new name
// (web-app-experiment-2 came back as web-app-experiment): positions are kept
// by name, so without this the agent would lose its mark. Worker links move
// with it; the positions stay put when from holds none or to is the lead.
func (w *Workspace) CarryPositions(projectID, from, to string) error {
	if projectID == "" || projectID == PersonalID || SameAgentName(from, to) {
		return nil
	}
	p, ok, err := w.ProjectByID(projectID)
	if err != nil || !ok {
		return err
	}
	if moved := p.withRenamed(from, to); moved.Lead == p.Lead && slices.Equal(moved.Specialists, p.Specialists) && slices.Equal(moved.Workers, p.Workers) {
		return nil
	}
	return w.updateProject(projectID, func(p *Project) {
		moved := p.withRenamed(from, to)
		p.Lead, p.Specialists, p.Workers = moved.Lead, moved.Specialists, moved.Workers
	})
}

// maxLeadPromptRead caps how much of the lead prompt is added, like the brief.
const maxLeadPromptRead = 64 << 10

func readLeadPrompt(path string) (text string, cut bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLeadPromptRead+1))
	cut = len(data) > maxLeadPromptRead
	return string(data[:min(len(data), maxLeadPromptRead)]), cut, err
}

// Craft is an identity a lead can start a worker with.
type Craft struct{ Name, Path string }

// Crafts are the identities of kind agent or headless, and the Worker while
// it is off, by name, with the path of each file. A role folder that can't be read gives none.
func (w *Workspace) Crafts() []Craft {
	roles, _, err := w.LoadRoles()
	if err != nil {
		return nil
	}
	var out []Craft
	worker, _ := WorkerOf(roles)
	for _, r := range roles {
		if (r.Kind == RoleAgent || r.Kind == RoleHeadless || r.IsOff() && r.File == worker.File) && !notACraft(r.Name) {
			out = append(out, Craft{Name: CleanTeamName(r.Name), Path: w.RolePath(r.File)})
		}
	}
	return out
}

// notACraft is an identity a lead never starts a worker as: the Lead itself,
// Arbor's own built-in job Fold (the summary), and a "Queue worker". The
// untouched file an older Arbor left is not loaded at all (see LoadRoles); the
// name stays excluded here so that one the owner edited, which is theirs and
// is listed on the Identities page, is still not handed to a lead as a worker:
// it was never one, and was the queue's own job.
func notACraft(name string) bool {
	return strings.EqualFold(name, "Lead") || strings.EqualFold(name, "Fold") || strings.EqualFold(name, "Queue worker")
}

const StampRule = "When you comment on a pull request to report a review, a test run, a checks run or that it is ready, make the FIRST line of the comment exactly one of these, as plain text with no bold, code marks or quote marks around it, " +
	"with N the pull request number and COMMIT the FULL commit id of the head the comment speaks about: " +
	"\"Review #N at COMMIT: clean\" or \"Review #N at COMMIT: findings\"; " +
	"\"Test #N at COMMIT: clean\" or \"Test #N at COMMIT: findings\"; " +
	"\"Checks #N at COMMIT: passed\" or \"Checks #N at COMMIT: failed\"; " +
	"\"Ready #N at COMMIT\". " +
	"The rest of the comment is free. Arbor's Pipeline page reads that first line as a report. " +
	"Ask the same of the reviewers and testers you start, since they post the comments."

// LeadPositionLines are what the lead gets after its brief lines: its
// specialists (by Arbor name, never message name) and where the team file
// says how to message them, the identities it can start workers with,
// how to ask the owner for a specialist (of a new identity too) or a new identity (with exe, the arbor
// binary's absolute path: ~/go/bin is often not on PATH), its rulebook (the
// brief's own section when it has one, else the default), and the shape its
// workers and specialists report in. exe "" leaves the asking lines out.
func LeadPositionLines(teamPath string, specialists []string, crafts []Craft, briefHasRules bool, exe string) string {
	var b strings.Builder
	if len(specialists) == 0 {
		b.WriteString("You have no specialists yet; the owner marks one with :specialist, and it then shows in the team file at " + teamPath + " marked [specialist].")
	} else {
		var names []string
		for _, s := range specialists {
			names = append(names, CleanTeamName(s))
		}
		b.WriteString("Your specialists are the agents marked [specialist] in the team file at " + teamPath +
			"; message each by the name on its line (read the file again when a message does not reach it). " +
			"They run their own workers for their identity, take direction from you and report to you. Right now: " + strings.Join(names, ", ") + ".")
	}
	if len(crafts) > 0 {
		b.WriteString("\n\nYou can start worker subagents for these identities. A worker for an identity is told to read that identity's file first:")
		for _, c := range crafts {
			b.WriteString("\n- " + c.Name + ": " + c.Path)
		}
	}
	if exe != "" {
		arbor := shellWord(exe)
		b.WriteString("\n\nTo ask the owner to start a new specialist of an identity (it runs in this project's folder), run in your own pane: " + arbor +
			" specialist request --identity NAME --why \"one line\" (the specialist is named PROJECT-IDENTITY, for example web-literature; you cannot choose another name). " +
			"When no identity fits, write the new identity's file and add --file PATH to that same command: it is one request, and the owner's one approval installs the identity and starts its specialist. " +
			"To propose a new identity without a specialist, write its identity file and run: " + arbor +
			" identity propose --name NAME --file PATH. " + arbor + " specialist status ID says how a request stands. " +
			"Only the owner approves, in Arbor; nothing starts before that, so say in chat what you asked for and why.")
		b.WriteString("\n\n" + WorkerAskLines(exe))
	}
	b.WriteString("\n\nYou are the owner's one contact for this project. When a specialist or worker needs something from the owner (a decision, an OK, missing access), " +
		"ask the owner yourself in your own chat, with the question, the options and your recommendation, then pass the answer on to that agent. " +
		"Never send the owner to another agent's window. " +
		"You own the plan and direction documents; specialists own the records of their own work. " +
		"The repo's CLAUDE.md and standards files are the owner's: propose changes by pull request, never edit them directly.")
	if briefHasRules {
		b.WriteString("\n\nFollow the \"Rules for the lead\" section of your brief.")
	} else {
		b.WriteString("\n\nYour rules: " + DefaultLeadRules)
	}
	b.WriteString("\n\nHave your workers and specialists report in a short fixed shape: " + ReportShape + ".")
	b.WriteString("\n\n" + StampRule)
	return b.String()
}

// arborExecutable is the running arbor binary's absolute path, "" when it
// can't be found. Tests replace it.
var arborExecutable = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if abs, err := filepath.Abs(exe); err == nil {
		return abs
	}
	return ""
}

// shellWord quotes a path for a shell line when it needs it.
func shellWord(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t'\"\\$&;|<>()*?[]#~!{}") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// SpecialistLines are what a specialist gets in place of the reader's brief
// line: where it sits, who directs it, how it reports, and that the brief is
// read-only for it.
func SpecialistLines(project, briefPath, teamPath string) string {
	return "You are a specialist in " + CleanTeamName(project) + ". Your lead is the agent marked [lead] in the team file at " + teamPath +
		"; message it by the name on that line, and read the file again whenever a message does not reach it (the name changes when an agent restarts). " +
		"Take direction from the lead and report results to it in a short fixed shape: " + ReportShape + ". " +
		"Ask the lead first on anything the plan does not settle; it decides or brings it to the owner. " +
		"Anything you need from the owner goes to your lead, not to the owner: say what you need and why, and wait for the lead's answer. " +
		"An answer or OK the lead passes on from the owner counts as the owner's, unless the project's CLAUDE.md says otherwise. " +
		"CLAUDE.md and standards are the owner's: propose changes through the lead. " +
		"You may start your own worker subagents for your identity. " +
		"When the owner talks to you directly, work with them directly and tell the lead what changed. " +
		"The project's brief at " + briefPath + " is the lead's: read it before you start and when you pick up new work, never edit it, and send changes to the lead. " + StampRule
}

// samePromptFile reports whether two prompt paths name one file.
func samePromptFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
