package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// This file is the requests a project's lead makes to the owner: start a
// specialist of a craft, or install a new craft (an identity) the lead wrote.
//
// The idea in plain words: only the owner starts agents. A lead that knows it
// needs, say, a literature specialist runs "arbor specialist request" in its
// own pane; that writes one small file here, and the owner sees it in the
// inbox's Requests group and says yes (y) or no (n) there. Nothing starts and
// nothing goes into roles/ before that yes, and nothing in a file can say yes:
// a request file only ever asks. A new craft's file waits in a drafts folder
// until it is approved.
//
// The files, all under the Arbor home, private (0700 folders, 0600 files),
// written atomically under one lock:
//
//	requests/<id>.json      one request and how it ended
//	requests/.lock          the lock every change takes
//	craft-drafts/<id>.md    a proposed craft's file, until it is installed or dropped

// RequestKind is what a request asks for.
type RequestKind string

// The kinds.
const (
	RequestSpecialist RequestKind = "specialist" // start an agent of a craft as a specialist
	RequestCraft      RequestKind = "craft"      // install a new craft into roles/
)

// RequestState is where a request stands.
type RequestState string

// The states. Waiting is the only one the owner can act on; Approving is held
// for the few seconds an approved specialist takes to start.
const (
	RequestWaiting   RequestState = "waiting"
	RequestApproving RequestState = "approving"
	RequestStarted   RequestState = "started"   // a specialist: Outcome is its name
	RequestInstalled RequestState = "installed" // a craft: Outcome is its file
	RequestDeclined  RequestState = "declined"
	RequestExpired   RequestState = "expired"
)

// The limits.
const (
	// RequestTTL is how long a request waits for the owner before it expires.
	RequestTTL = 24 * time.Hour
	// MaxOpenRequests is how many waiting requests one lead may have.
	MaxOpenRequests = 5
	// MaxCraftFile is the biggest craft file a lead may propose.
	MaxCraftFile = 32 << 10
	// approvingFor is how long a request may stay Approving: an Arbor that
	// stopped in the middle of a start leaves it waiting again after this.
	approvingFor = 10 * time.Minute
	// keepDecided is how long a request that ended stays on disk (for
	// "arbor specialist status").
	keepDecided = 7 * 24 * time.Hour
	// maxWhy and maxRequests keep the files and the folder small.
	maxWhy      = 200
	maxRequests = 300
)

// RequestsDir and DraftsDir are the folders' names in the Arbor home.
const (
	RequestsDir = "requests"
	DraftsDir   = "craft-drafts"
)

// Request is one request, as its file holds it.
type Request struct {
	ID        string       `json:"id"`
	Kind      RequestKind  `json:"kind"`
	ProjectID string       `json:"project_id"`
	Project   string       `json:"project"`        // the project's name when it was asked
	Lead      string       `json:"lead"`           // the lead that asked
	Craft     string       `json:"craft"`          // the craft: the one asked for, or the new one's name
	Name      string       `json:"name,omitempty"` // a specialist: the agent's name
	Why       string       `json:"why,omitempty"`
	Created   time.Time    `json:"created"`
	State     RequestState `json:"state"`
	// Outcome is the started agent's name or the installed craft's file.
	Outcome string    `json:"outcome,omitempty"`
	Decided time.Time `json:"decided,omitempty"`
	// Note is why the last approve did not go through ("" for none).
	Note string `json:"note,omitempty"`
	// Attempt is the token of the approve in progress (BeginApprove): only
	// that attempt may record how the start went.
	Attempt string `json:"attempt,omitempty"`
}

// futureSlack is how far in the future a time in a request may be (clocks
// differ a little); a request dated later than that counts as expired.
const futureSlack = time.Minute

// StateAt is the request's state at now: a waiting request older than
// RequestTTL is expired, one dated in the future is expired, and one left
// Approving for too long (or with a start time in the future) is waiting
// again (or expired).
func (r Request) StateAt(now time.Time) RequestState {
	if r.Created.After(now.Add(futureSlack)) {
		return RequestExpired
	}
	switch r.State {
	case RequestApproving:
		if !r.Decided.After(now.Add(futureSlack)) && now.Sub(r.Decided) < approvingFor {
			return RequestApproving
		}
		fallthrough
	case RequestWaiting:
		if now.Sub(r.Created) >= RequestTTL {
			return RequestExpired
		}
		return RequestWaiting
	case RequestStarted, RequestInstalled, RequestDeclined, RequestExpired:
		return r.State
	}
	return RequestExpired // a word this Arbor does not know never counts as open
}

// Stale reports whether the request was being approved and that attempt
// went quiet (Arbor stopped in the middle of a start, or a write failed).
func (r Request) Stale(now time.Time) bool {
	return r.State == RequestApproving && r.StateAt(now) != RequestApproving
}

// Open reports whether the request still waits on the owner at now.
func (r Request) Open(now time.Time) bool {
	s := r.StateAt(now)
	return s == RequestWaiting || s == RequestApproving
}

// StatusLine is what "arbor specialist status" prints for it.
func (r Request) StatusLine(now time.Time) string {
	switch s := r.StateAt(now); s {
	case RequestWaiting:
		return "waiting"
	case RequestApproving:
		return "waiting (the owner approved it; it is starting)"
	case RequestStarted:
		return "started as " + r.Outcome
	case RequestInstalled:
		return "installed as " + r.Craft
	case RequestDeclined:
		return "declined"
	case RequestExpired:
		return "expired"
	}
	return "expired"
}

// requestIDRe is the only shape a request id has, so an id typed on the
// command line can never name a path.
var requestIDRe = regexp.MustCompile(`^r[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

// ValidRequestID reports whether id has a request id's shape.
func ValidRequestID(id string) bool { return requestIDRe.MatchString(id) }

// agentNameRe is the session name rule Arbor's starts use (tmuxdesk.ValidName).
var agentNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,40}$`)

// ValidAgentName reports whether name is a name Arbor can start an agent under.
func ValidAgentName(name string) bool { return agentNameRe.MatchString(name) }

func newRequestID(now time.Time) string {
	var b [3]byte
	_, _ = io.ReadFull(rand.Reader, b[:])
	return "r" + now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

func (w *Workspace) requestsDir() string { return filepath.Join(w.home, RequestsDir) }
func (w *Workspace) draftsDir() string   { return filepath.Join(w.home, DraftsDir) }

func (w *Workspace) requestPath(id string) string {
	return filepath.Join(w.requestsDir(), id+".json")
}

// DraftPath is where a proposed craft's file waits.
func (w *Workspace) DraftPath(id string) string { return filepath.Join(w.draftsDir(), id+".md") }

// lockRequests takes the lock every request change holds.
func (w *Workspace) lockRequests() (*Lock, error) {
	if err := w.ensureDirInsideHome(w.requestsDir()); err != nil {
		return nil, err
	}
	lock, err := flockWait(filepath.Join(w.requestsDir(), ".lock"))
	if errors.Is(err, ErrLockBusy) {
		return nil, errors.New("the requests are busy in another Arbor window, try again")
	}
	return lock, err
}

// ReadRequest reads one request. ok is false when there is none with the id.
func (w *Workspace) ReadRequest(id string) (Request, bool, error) {
	if !ValidRequestID(id) {
		return Request{}, false, nil
	}
	var r Request
	found, err := readJSON(w.requestPath(id), &r)
	if err != nil || !found {
		return Request{}, false, err
	}
	if r.ID != id {
		return Request{}, false, fmt.Errorf("%s holds another request", w.requestPath(id))
	}
	return r, true, nil
}

// ListRequests reads every request, oldest first. A file that can't be read
// is skipped and counted in damaged.
func (w *Workspace) ListRequests() (out []Request, damaged int, err error) {
	entries, err := os.ReadDir(w.requestsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read %s: %w", RequestsDir, err)
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !ValidRequestID(id) {
			continue
		}
		r, found, rerr := w.ReadRequest(id)
		if rerr != nil || !found {
			damaged++
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.Before(out[j].Created)
		}
		return out[i].ID < out[j].ID
	})
	return out, damaged, nil
}

// SpecialistAsk is what "arbor specialist request" asks for.
type SpecialistAsk struct {
	ProjectID string
	Lead      string // the lead asking (the agent whose pane it runs in)
	Craft     string
	Name      string // the agent's name, already chosen and checked against tmux
	Why       string
}

// ErrNotLead is the refusal for an agent that is not the project's lead.
var ErrNotLead = errors.New("only a project's lead can ask for this")

// LeadProjects are the projects whose lead is the named agent.
func (w *Workspace) LeadProjects(agent string) ([]Project, error) {
	projects, err := w.ListProjects()
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, p := range projects {
		if p.Lead != "" && !p.IsPersonal() && SameAgentName(p.Lead, agent) {
			out = append(out, p)
		}
	}
	return out, nil
}

// RequestCraft finds the craft a specialist can be asked for: an identity of
// kind agent in roles/, not Lead or Fold. The error says why not.
func (w *Workspace) RequestCraft(name string) (Role, error) {
	roles, _, err := w.LoadRoles()
	if err != nil {
		return Role{}, err
	}
	r, ok := FindRole(roles, strings.TrimSpace(name))
	switch {
	case !ok:
		return Role{}, fmt.Errorf("no craft is called %q; the crafts are: %s", cleanOneLine(name, 40), strings.Join(craftNames(roles), ", "))
	case notACraft(r.Name):
		return Role{}, fmt.Errorf("%s is not a craft (Lead and Fold can't be asked for); the crafts are: %s", r.Name, strings.Join(craftNames(roles), ", "))
	case r.Kind != RoleAgent:
		return Role{}, fmt.Errorf("%s is a %s identity, not one an agent starts as; the crafts are: %s", r.Name, r.Kind, strings.Join(craftNames(roles), ", "))
	}
	return r, nil
}

func craftNames(roles []Role) []string {
	var out []string
	for _, r := range roles {
		if r.Kind == RoleAgent && !notACraft(r.Name) {
			out = append(out, r.Name)
		}
	}
	if len(out) == 0 {
		out = []string{"(none)"}
	}
	return out
}

// AgentNameTaken reports whether a name is already some agent's in Arbor's
// files: a project's lead or specialist, or the agent of an open request.
func (w *Workspace) AgentNameTaken(name string, now time.Time) (bool, error) {
	return w.agentNameTakenBut(name, now, "")
}

// agentNameTakenBut is AgentNameTaken leaving out the request with id except
// (the one being approved holds its own name).
func (w *Workspace) agentNameTakenBut(name string, now time.Time, except string) (bool, error) {
	projects, err := w.ListProjects()
	if err != nil {
		return false, err
	}
	for _, p := range projects {
		if p.Lead != "" && SameAgentName(p.Lead, name) {
			return true, nil
		}
		for _, s := range p.Specialists {
			if SameAgentName(s, name) {
				return true, nil
			}
		}
	}
	reqs, _, err := w.ListRequests()
	if err != nil {
		return false, err
	}
	for _, r := range reqs {
		if r.ID != except && r.Kind == RequestSpecialist && r.Open(now) && SameAgentName(r.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

// openBy counts a lead's open requests in one project.
func openBy(reqs []Request, projectID, lead string, now time.Time) int {
	n := 0
	for _, r := range reqs {
		if r.ProjectID == projectID && SameAgentName(r.Lead, lead) && r.Open(now) {
			n++
		}
	}
	return n
}

// checkAsker refuses an asker that is not the project's lead, or one with too
// many open requests. It runs under the requests lock.
func (w *Workspace) checkAsker(projectID, lead string, now time.Time) (Project, error) {
	p, ok, err := w.ProjectByID(projectID)
	switch {
	case err != nil:
		return Project{}, err
	case !ok || p.IsPersonal() || p.Lead == "" || !SameAgentName(p.Lead, lead):
		return Project{}, ErrNotLead
	}
	reqs, _, err := w.ListRequests()
	if err != nil {
		return Project{}, err
	}
	if openBy(reqs, projectID, lead, now) >= MaxOpenRequests {
		return Project{}, fmt.Errorf("%s already has %d requests waiting on the owner; wait for an answer (or for one to expire) before asking again", cleanOneLine(lead, 40), MaxOpenRequests)
	}
	return p, nil
}

// AskSpecialist writes a request for a specialist. It is refused when the
// asker is not the project's lead, the craft is not one (RequestCraft), the
// name breaks the name rules or is taken, or the lead has MaxOpenRequests
// waiting already.
func (w *Workspace) AskSpecialist(a SpecialistAsk, now time.Time) (Request, error) {
	why := cleanOneLine(a.Why, maxWhy)
	switch {
	case strings.TrimSpace(why) == "":
		return Request{}, errors.New("say in one line why the specialist is needed (--why)")
	case !ValidAgentName(a.Name):
		return Request{}, fmt.Errorf("%q is not a name Arbor can start an agent under: letters, digits, - and _, starting with a letter or digit, up to 41 characters", cleanOneLine(a.Name, 60))
	}
	role, err := w.RequestCraft(a.Craft)
	if err != nil {
		return Request{}, err
	}
	lock, err := w.lockRequests()
	if err != nil {
		return Request{}, err
	}
	defer lock.Release()
	p, err := w.checkAsker(a.ProjectID, a.Lead, now)
	if err != nil {
		return Request{}, err
	}
	if SameAgentName(a.Name, a.Lead) {
		return Request{}, fmt.Errorf("%s is your own name, so no specialist can be started under it", a.Name)
	}
	if taken, err := w.AgentNameTaken(a.Name, now); err != nil {
		return Request{}, err
	} else if taken {
		return Request{}, fmt.Errorf("the name %s is taken", a.Name)
	}
	r := Request{
		ID: newRequestID(now), Kind: RequestSpecialist, ProjectID: p.ID, Project: p.Name,
		Lead: p.Lead, Craft: role.Name, Name: a.Name, Why: why, Created: now, State: RequestWaiting,
	}
	if err := w.writeRequest(r); err != nil {
		return Request{}, err
	}
	w.pruneRequests(now)
	return r, nil
}

// CraftProposal is what "arbor craft propose" hands over.
type CraftProposal struct {
	ProjectID string
	Lead      string
	Name      string
	Data      []byte // the file as read, at most MaxCraftFile bytes
}

// checkCraftFile parses a proposed craft and says why it can't be one: it
// must be an identity of kind agent, with no prompt_file, not a variant of
// Lead, named as asked, a name no identity in roles/ has.
func (w *Workspace) checkCraftFile(name string, data []byte) (Role, string, error) {
	name = strings.TrimSpace(name)
	file := roleSlug(name) + ".md"
	switch {
	case len(data) > MaxCraftFile:
		return Role{}, "", fmt.Errorf("the file is %d bytes; a craft file may be at most %d", len(data), MaxCraftFile)
	case name == "" || roleSlug(name) == "" || cleanOneLine(name, 60) != name:
		return Role{}, "", errors.New("give the craft a short name with letters or digits in it (--name)")
	case notACraft(name):
		return Role{}, "", fmt.Errorf("%s is not a craft name Arbor allows", name)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	r, err := parseRole(file, text)
	if err != nil {
		return Role{}, "", fmt.Errorf("the file is not an identity Arbor can read: %w", err)
	}
	switch {
	case r.Kind != RoleAgent:
		return Role{}, "", fmt.Errorf("a craft is kind: agent, and this file says kind: %s", r.Kind)
	case r.PromptFile != "":
		return Role{}, "", errors.New("a proposed craft can't name a prompt_file: write the prompt in the file itself")
	case r.ExtraFlags != "":
		return Role{}, "", errors.New("a proposed craft can't carry extra_flags: only the owner adds flags to an identity")
	case strings.EqualFold(r.VariantOf, "Lead"):
		return Role{}, "", errors.New("a craft can't be a variant of Lead")
	case !strings.EqualFold(r.Name, name):
		return Role{}, "", fmt.Errorf("the file's name line says %q, not %q; make them the same", cleanOneLine(r.Name, 40), name)
	}
	roles, _, err := w.LoadRoles()
	if err != nil {
		return Role{}, "", err
	}
	if _, taken := FindRole(roles, name); taken {
		return Role{}, "", fmt.Errorf("an identity called %s is already in roles/", name)
	}
	if _, err := os.Lstat(w.RolePath(file)); err == nil {
		return Role{}, "", fmt.Errorf("roles/%s already exists", file)
	}
	return r, file, nil
}

// ProposeCraft copies a lead's new craft into the drafts folder and writes a
// request for it. Nothing goes into roles/ until the owner approves it.
func (w *Workspace) ProposeCraft(c CraftProposal, now time.Time) (Request, error) {
	r, _, err := w.checkCraftFile(c.Name, c.Data)
	if err != nil {
		return Request{}, err
	}
	lock, err := w.lockRequests()
	if err != nil {
		return Request{}, err
	}
	defer lock.Release()
	p, err := w.checkAsker(c.ProjectID, c.Lead, now)
	if err != nil {
		return Request{}, err
	}
	reqs, _, err := w.ListRequests()
	if err != nil {
		return Request{}, err
	}
	for _, o := range reqs {
		if o.Kind == RequestCraft && o.Open(now) && strings.EqualFold(o.Craft, r.Name) {
			return Request{}, fmt.Errorf("a craft called %s is already waiting on the owner (%s)", r.Name, o.ID)
		}
	}
	req := Request{
		ID: newRequestID(now), Kind: RequestCraft, ProjectID: p.ID, Project: p.Name,
		Lead: p.Lead, Craft: r.Name, Created: now, State: RequestWaiting,
	}
	if err := w.ensureDirInsideHome(w.draftsDir()); err != nil {
		return Request{}, err
	}
	if err := writeFileAtomic(w.DraftPath(req.ID), c.Data); err != nil {
		return Request{}, err
	}
	if err := w.writeRequest(req); err != nil {
		_ = os.Remove(w.DraftPath(req.ID))
		return Request{}, err
	}
	w.pruneRequests(now)
	return req, nil
}

// ReadDraft reads a proposed craft's file (for the inbox's details).
func (w *Workspace) ReadDraft(id string) (string, error) {
	if !ValidRequestID(id) {
		return "", errors.New("not a request id")
	}
	f, err := os.Open(w.DraftPath(id))
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxCraftFile+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxCraftFile {
		return "", errors.New("the draft is bigger than a craft file may be")
	}
	return string(data), nil
}

func (w *Workspace) writeRequest(r Request) error {
	if err := w.checkDirInsideHome(w.requestsDir()); err != nil {
		return err
	}
	return writeJSON(w.requestPath(r.ID), r)
}

// pruneRequests removes requests that ended (or expired) more than
// keepDecided ago, and the oldest when there are too many, with their
// drafts. Called with the lock held; failures are left for the next time.
func (w *Workspace) pruneRequests(now time.Time) {
	reqs, _, err := w.ListRequests()
	if err != nil {
		return
	}
	drop := func(r Request) {
		_ = os.Remove(w.requestPath(r.ID))
		_ = os.Remove(w.DraftPath(r.ID))
	}
	var kept []Request
	for _, r := range reqs {
		if !r.Open(now) && now.Sub(r.Created) > keepDecided {
			drop(r)
			continue
		}
		if !r.Open(now) && r.Kind == RequestCraft {
			_ = os.Remove(w.DraftPath(r.ID)) // a draft is only needed while it waits
		}
		kept = append(kept, r)
	}
	for len(kept) > maxRequests && !kept[0].Open(now) {
		drop(kept[0])
		kept = kept[1:]
	}
}

// ---- the owner's answers (only the inbox calls these) ----

// ErrRequestClosed is the refusal for a request that no longer waits.
var ErrRequestClosed = errors.New("that request is no longer waiting")

// changeRequest is every answer: under the lock it reads the request fresh,
// lets change edit it, and writes it back. Nothing is written when change
// refuses.
func (w *Workspace) changeRequest(id string, change func(*Request) error) (Request, error) {
	lock, err := w.lockRequests()
	if err != nil {
		return Request{}, err
	}
	defer lock.Release()
	r, ok, err := w.ReadRequest(id)
	if err != nil {
		return Request{}, err
	}
	if !ok {
		return Request{}, errors.New("that request is gone")
	}
	if err := change(&r); err != nil {
		return r, err
	}
	return r, w.writeRequest(r)
}

// answerable refuses a request the owner can't answer now: not waiting
// (expired, already answered, being started) or whose lead is no longer the
// project's lead.
func (w *Workspace) answerable(r Request, now time.Time) error {
	switch s := r.StateAt(now); s {
	case RequestWaiting:
	case RequestExpired:
		return errors.New("that request expired (requests wait " + RequestTTL.String() + ")")
	case RequestApproving, RequestStarted, RequestInstalled, RequestDeclined:
		return fmt.Errorf("%w (%s)", ErrRequestClosed, r.StatusLine(now))
	default:
		return ErrRequestClosed
	}
	p, ok, err := w.ProjectByID(r.ProjectID)
	if err != nil {
		return err
	}
	if !ok || p.Lead == "" || !SameAgentName(p.Lead, r.Lead) {
		return fmt.Errorf("%s is no longer the lead of %s, so its request can't be answered", cleanOneLine(r.Lead, 40), cleanOneLine(r.Project, 40))
	}
	return nil
}

// DeclineRequest is n: the request ends declined (a craft's draft is removed).
func (w *Workspace) DeclineRequest(id string, now time.Time) (Request, error) {
	r, err := w.changeRequest(id, func(r *Request) error {
		if err := w.answerable(*r, now); err != nil {
			return err
		}
		r.State, r.Decided, r.Note = RequestDeclined, now, ""
		return nil
	})
	if err == nil && r.Kind == RequestCraft {
		_ = os.Remove(w.DraftPath(id))
	}
	return r, err
}

// ErrChanged is the refusal of an answer to a request whose files changed
// since the owner looked at them.
var ErrChanged = errors.New("the request changed since you looked: look again")

// RequestSnapshot is a request as the owner is shown it: the request, the
// craft's facts (what it starts with), a proposed craft's whole file, and a
// hash over all of it. An answer passes the hash it was given, and is refused
// when the files say something else by then (ErrChanged).
type RequestSnapshot struct {
	Request Request
	Facts   string // "model opus · permission plan · skips permission prompts"
	Draft   string // a proposed craft's file
	Hash    string
}

// SnapshotRequest reads a request (and its draft or craft) for showing it.
func (w *Workspace) SnapshotRequest(id string) (RequestSnapshot, error) {
	r, ok, err := w.ReadRequest(id)
	if err != nil {
		return RequestSnapshot{}, err
	}
	if !ok {
		return RequestSnapshot{}, errors.New("that request is gone")
	}
	return w.snapshotOf(r), nil
}

// snapshotOf builds the snapshot of a request read just now. What can't be
// read is said in Facts, and is part of the hash like the rest.
func (w *Workspace) snapshotOf(r Request) RequestSnapshot {
	s := RequestSnapshot{Request: r}
	var roleText string
	switch r.Kind {
	case RequestCraft:
		draft, err := w.ReadDraft(r.ID)
		if err != nil {
			s.Facts = "the proposed file can't be read: " + cleanOneLine(err.Error(), 100)
			break
		}
		s.Draft = draft
		role, err := parseRole(roleSlug(r.Craft)+".md", strings.ReplaceAll(draft, "\r\n", "\n"))
		if err != nil {
			s.Facts = "not an identity Arbor can read: " + cleanOneLine(err.Error(), 100)
			break
		}
		s.Facts = RoleFacts(role)
	case RequestSpecialist:
		role, err := w.RequestCraft(r.Craft)
		if err != nil {
			s.Facts = "can't start: " + cleanOneLine(err.Error(), 100)
			break
		}
		s.Facts = RoleFacts(role)
		if data, err := os.ReadFile(w.RolePath(role.File)); err == nil {
			roleText = string(data)
		}
	}
	sum := sha256.New()
	for _, part := range []string{r.ID, string(r.Kind), r.ProjectID, r.Lead, r.Craft, r.Name, r.Why,
		r.Created.UTC().Format(time.RFC3339Nano), s.Facts, roleText, s.Draft} {
		sum.Write([]byte(part))
		sum.Write([]byte{0})
	}
	s.Hash = hex.EncodeToString(sum.Sum(nil))
	return s
}

// RoleFacts is what an identity starts with, in one line: its model, effort,
// permission mode and whether it skips permission prompts.
func RoleFacts(r Role) string {
	var parts []string
	add := func(k, v string) {
		if v != "" {
			parts = append(parts, k+" "+cleanOneLine(v, 40))
		}
	}
	add("model", r.Model)
	add("effort", r.Effort)
	add("permission", r.Permission)
	if r.SkipPermissions {
		parts = append(parts, "skips permission prompts")
	}
	if r.Backend != "" && r.Backend != BackendClaudeCode {
		parts = append(parts, "on "+cleanOneLine(r.Backend, 20))
	}
	if len(parts) == 0 {
		return "the default model and permissions"
	}
	return strings.Join(parts, " · ")
}

// ApproveResult is how BeginApprove went: the request held as Approving with
// its attempt's token, or (AlreadyStarted) a stale approve whose agent turned
// out to be running, now recorded as started.
type ApproveResult struct {
	Request        Request
	Attempt        string
	AlreadyStarted bool
}

// BeginApprove is y on a specialist request. hash is the snapshot the owner
// was shown; inUse says whether an agent of that name exists now (the list
// or a tmux session). It is held as Approving with a new attempt token while
// the agent starts, so a second y (here or in another window) can't start it
// twice. A stale approve whose agent is running is recorded as started and
// nothing more starts. A name taken by now is refused, never changed.
func (w *Workspace) BeginApprove(id, hash string, now time.Time, inUse func(name string) (bool, error)) (ApproveResult, error) {
	var res ApproveResult
	r, err := w.changeRequest(id, func(r *Request) error {
		if r.Kind != RequestSpecialist {
			return errors.New("that is not a request for a specialist")
		}
		running, err := inUse(r.Name)
		if err != nil {
			return fmt.Errorf("Arbor can't tell whether an agent called %s runs (%s); try again", r.Name, cleanOneLine(err.Error(), 80))
		}
		if r.Stale(now) && r.StateAt(now) != RequestExpired && running {
			// The last approve started it and then lost track: record it.
			r.State, r.Outcome, r.Decided, r.Attempt, r.Note = RequestStarted, r.Name, now, "", ""
			res.AlreadyStarted = true
			return nil
		}
		if err := w.answerable(*r, now); err != nil {
			return err
		}
		if w.snapshotOf(*r).Hash != hash {
			return ErrChanged
		}
		if !ValidAgentName(r.Name) {
			return errors.New("the request names an agent Arbor can't start")
		}
		taken, err := w.agentNameTakenBut(r.Name, now, r.ID)
		if err != nil {
			return err
		}
		if taken || running {
			return fmt.Errorf("the name %s is taken; n declines, the lead can ask again", r.Name)
		}
		r.State, r.Decided, r.Note, r.Attempt = RequestApproving, now, "", newToken()
		res.Attempt = r.Attempt
		return nil
	})
	res.Request = r
	return res, err
}

func newToken() string {
	var b [8]byte
	_, _ = io.ReadFull(rand.Reader, b[:])
	return hex.EncodeToString(b[:])
}

// errNotThisAttempt is the refusal of a start's outcome when the request is
// no longer held by that attempt.
var errNotThisAttempt = errors.New("the request was answered elsewhere in the meantime")

// FinishApprove records that the approved specialist started under name. Only
// the attempt that holds the request may record it.
func (w *Workspace) FinishApprove(id, attempt, name string, now time.Time) error {
	_, err := w.changeRequest(id, func(r *Request) error {
		if r.State != RequestApproving || attempt == "" || r.Attempt != attempt {
			return errNotThisAttempt
		}
		r.State, r.Outcome, r.Decided, r.Note, r.Attempt = RequestStarted, name, now, "", ""
		return nil
	})
	return err
}

// AbandonApprove puts a request whose start failed back to waiting, with why.
// A request no longer held by that attempt is left alone.
func (w *Workspace) AbandonApprove(id, attempt, why string) error {
	_, err := w.changeRequest(id, func(r *Request) error {
		if r.State != RequestApproving || attempt == "" || r.Attempt != attempt {
			return errNotThisAttempt
		}
		r.State, r.Note, r.Attempt = RequestWaiting, cleanOneLine(why, 200), ""
		return nil
	})
	if errors.Is(err, errNotThisAttempt) {
		return nil
	}
	return err
}

// InstallCraft is y on a craft request. hash is the snapshot the owner was
// shown (the whole file). Under the lock the draft is read and checked again,
// refused when anything changed since (ErrChanged), and exactly those bytes
// are written into roles/ under the craft's name (never over a file, and
// refused when an identity has the name by now); then the draft is removed.
func (w *Workspace) InstallCraft(id, hash string, now time.Time) (Request, error) {
	return w.changeRequest(id, func(r *Request) error {
		if r.Kind != RequestCraft {
			return errors.New("that is not a proposed craft")
		}
		if err := w.answerable(*r, now); err != nil {
			return err
		}
		s := w.snapshotOf(*r)
		if s.Hash != hash {
			return ErrChanged
		}
		text := s.Draft
		_, file, err := w.checkCraftFile(r.Craft, []byte(text))
		if err != nil {
			return err
		}
		if err := w.ensureDirInsideHome(w.RolesDir()); err != nil {
			return err
		}
		f, err := os.OpenFile(w.RolePath(file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("roles/%s already exists", file)
		}
		if err != nil {
			return err
		}
		_, werr := f.WriteString(text)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			_ = os.Remove(w.RolePath(file))
			return werr
		}
		_ = os.Remove(w.DraftPath(id))
		r.State, r.Outcome, r.Decided, r.Note = RequestInstalled, file, now, ""
		return nil
	})
}

// roleSlug is the file name a craft gets: lowercase letters, digits and
// single dashes (common.Slugify, which this package can't import).
func roleSlug(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	slug := b.String()
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	return slug
}

// ---- when each specialist was last active ----
//
// The inbox offers to retire a specialist that has done nothing for days. Arbor
// keeps no history of who was working when, so the agents poll stamps each
// specialist it sees working or needing the owner, and one it sees for the
// first time, into this one file (written at most every few minutes). A
// specialist is idle since its stamp.

// ActivityFile is the file's name in the Arbor home.
const ActivityFile = "specialist-activity.json"

// maxActivity keeps the file small; the oldest stamps go first.
const maxActivity = 500

type activityFile struct {
	Seen map[string]time.Time `json:"seen"`
}

// ActivityKey is a specialist's key in the file.
func ActivityKey(projectID, name string) string { return projectID + "/" + sessionName(name) }

// ReadActivity reads the stamps. A missing file is none.
func (w *Workspace) ReadActivity() (map[string]time.Time, error) {
	var f activityFile
	if _, err := readJSON(filepath.Join(w.home, ActivityFile), &f); err != nil {
		return map[string]time.Time{}, err
	}
	if f.Seen == nil {
		f.Seen = map[string]time.Time{}
	}
	return f.Seen, nil
}

// SaveActivity merges the stamps into the file (the newer of two wins), under
// a lock so two windows keep each other's.
func (w *Workspace) SaveActivity(seen map[string]time.Time) error {
	path := filepath.Join(w.home, ActivityFile)
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockWait(path + ".lock")
	if err != nil {
		return err
	}
	defer lock.Release()
	old, err := w.ReadActivity()
	if err != nil {
		old = map[string]time.Time{} // a damaged file is replaced
	}
	for k, at := range seen {
		if k != "" && len(k) <= maxInboxKey && at.After(old[k]) {
			old[k] = at
		}
	}
	if len(old) > maxActivity {
		keys := make([]string, 0, len(old))
		for k := range old {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return old[keys[i]].After(old[keys[j]]) })
		for _, k := range keys[maxActivity:] {
			delete(old, k)
		}
	}
	data, err := json.MarshalIndent(activityFile{Seen: old}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}
