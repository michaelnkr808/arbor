package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is the requests a project's lead makes to the owner: start a
// specialist of an identity, or install a new identity the lead wrote.
//
// The idea in plain words: only the owner starts agents. A lead that knows it
// needs, say, a literature specialist runs "arbor specialist request" in its
// own pane; that writes one small file here, and the owner sees it in the
// inbox's Requests group and says yes (y) or no (n) there. Nothing starts and
// nothing goes into roles/ before that yes, and nothing in a file can say yes:
// a request file only ever asks. A new identity's file waits in a drafts folder
// until it is approved.
//
// The files, all under the Arbor home, private (0700 folders, 0600 files),
// written atomically under one lock:
//
//	requests/<id>.json      one request and how it ended
//	requests/.lock          the lock every change takes
//	craft-drafts/<id>.md    a proposed identity's file, until it is installed or dropped

// RequestKind is what a request asks for.
type RequestKind string

// The kinds.
const (
	RequestSpecialist RequestKind = "specialist" // start an agent of an identity as a specialist
	RequestCraft      RequestKind = "craft"      // install a new identity into roles/
	// RequestNewSpecialist is both in one answer: install a new identity the
	// lead wrote, then start a specialist of it ("arbor specialist request
	// --file"). Its draft waits in craft-drafts/ like a proposed identity's.
	RequestNewSpecialist RequestKind = "new-specialist"
)

// StartsSpecialist reports whether a y on the request starts a specialist.
func (r Request) StartsSpecialist() bool {
	return r.Kind == RequestSpecialist || r.Kind == RequestNewSpecialist
}

// HasDraft reports whether the request carries an identity file in craft-drafts/.
func (r Request) HasDraft() bool { return r.Kind == RequestCraft || r.Kind == RequestNewSpecialist }

// RequestState is where a request stands.
type RequestState string

// The states. Waiting is the only one the owner can act on; Approving is held
// for the few seconds an approved specialist takes to start.
const (
	RequestWaiting   RequestState = "waiting"
	RequestApproving RequestState = "approving"
	RequestStarted   RequestState = "started"   // a specialist: Outcome is its name
	RequestInstalled RequestState = "installed" // an identity: Outcome is its file; a new specialist: its identity went in, the start did not

	RequestDeclined RequestState = "declined"
	RequestExpired  RequestState = "expired"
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
	Craft     string       `json:"craft"`          // the identity: the one asked for, or the new one's name
	Name      string       `json:"name,omitempty"` // a specialist: the agent's name
	Program   string       `json:"program,omitempty"`
	Model     string       `json:"model,omitempty"`
	Effort    string       `json:"effort,omitempty"`
	Task      string       `json:"task,omitempty"`
	Proven    bool         `json:"proven,omitempty"`
	Why       string       `json:"why,omitempty"`
	Created   time.Time    `json:"created"`
	State     RequestState `json:"state"`
	// Outcome is the started agent's name or the installed identity's file.
	Outcome string    `json:"outcome,omitempty"`
	Decided time.Time `json:"decided,omitempty"`
	// Note is why the last approve did not go through ("" for none).
	Note string `json:"note,omitempty"`
	// Attempt is the token of the approve in progress (BeginApprove): only
	// that attempt may record how the start went.
	Attempt string `json:"attempt,omitempty"`
	// Installed is the file in roles/ a new specialist's identity went into
	// when the owner approved it ("" before that).
	Installed string `json:"installed,omitempty"`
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
		if r.Installed != "" {
			// Its identity is in roles/ already: it never waits again (its
			// draft is gone), the lead asks again without --file.
			return RequestInstalled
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

// LostStart reports whether Arbor lost track of a new specialist's start at
// now: its identity went into roles/, the approve went quiet before the outcome
// was recorded, and that was less than RequestTTL ago. It does not hold the
// agent's name (it is not Open), and the inbox lists it so the owner's y can
// record the specialist when it runs, as for a plain request.
func (r Request) LostStart(now time.Time) bool {
	return r.Kind == RequestNewSpecialist && r.State == RequestApproving && r.Installed != "" &&
		r.StateAt(now) == RequestInstalled && now.Sub(r.Decided) < RequestTTL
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
		if r.Kind == RequestNewSpecialist {
			return "started as " + r.Outcome + "; the identity " + r.Craft + " was installed too"
		}
		return "started as " + r.Outcome
	case RequestInstalled:
		if r.LostStart(now) {
			return "the identity " + r.Craft + " was installed, but Arbor lost track of the start of " + r.Name + ": it may be running (the owner's y in the inbox records it); if it is not, ask again without --file: arbor specialist request --identity " + r.Craft + " --why \"...\""
		}
		if r.Kind == RequestNewSpecialist {
			why := "Arbor lost track of the start"
			if r.Note != "" {
				why = r.Note
			}
			return "the identity " + r.Craft + " was installed, but " + r.Name + " did not start (" + why + "); ask again without --file: arbor specialist request --identity " + r.Craft + " --why \"...\""
		}
		return "installed as " + r.Craft
	case RequestDeclined:
		if r.Note != "" {
			return "closed (" + r.Note + ")"
		}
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

// DraftPath is where a proposed identity's file waits.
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
	Program   string
	Model     string
}

func SpecialistProgram(r Role, asked string) string {
	if asked != "" {
		return asked
	}
	return r.Backend
}

func (r Request) OwnerPicksProgram(role Role) bool {
	return r.StartsSpecialist() && SpecialistProgram(role, r.Program) == ""
}

func CheckSpecialistOn(r Role, program, model string) error {
	if program != "" && !slices.Contains(RoleBackends(), program) {
		return fmt.Errorf("no program is called %q; the programs are %s", cleanOneLine(program, 30), strings.Join(RoleBackends(), ", "))
	}
	on := SpecialistProgram(r, program)
	if on == "" {
		if model != "" {
			return fmt.Errorf("%s runs on any program, so a model goes with a program: name the program too, or leave both out and the owner picks them when approving", cleanOneLine(r.Name, 40))
		}
		return nil
	}
	if k := programs.ByID(on); !k.Allows(programs.StartIdentity) {
		return fmt.Errorf("%s can't start an agent from an identity", k.Name)
	}
	if err := ownerStartsOnly(r.On(on)); err != nil {
		if r.ProgramOr("") != on {
			k := programs.ByID(on)
			return fmt.Errorf("%s agents are started by the owner only, from Arbor's picker, since %s: ask the owner in chat instead", k.Name, k.Warning)
		}
		return err
	}
	if model != "" {
		if why := CheckProgramModel(on, model); why != "" {
			return fmt.Errorf("model %s on %s: %s", cleanOneLine(model, 60), programs.ByID(on).Name, why)
		}
	}
	return nil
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
	return w.requestCraftAmong(name, roles, func(k RoleKind) bool { return k == RoleAgent })
}

func (w *Workspace) requestCraftAmong(name string, roles []Role, takes func(RoleKind) bool) (Role, error) {
	r, ok := FindRole(roles, strings.TrimSpace(name))
	names := strings.Join(craftNames(roles, takes), ", ")
	switch {
	case !ok:
		return Role{}, fmt.Errorf("no identity is called %q; the identities are: %s", cleanOneLine(name, 40), names)
	case notACraft(r.Name):
		return Role{}, fmt.Errorf("%s is not an identity (Lead and Fold can't be asked for); the identities are: %s", r.Name, names)
	case r.Kind == RoleWorker && !takes(r.Kind):
		return Role{}, fmt.Errorf("%s is a worker: ask for it with arbor worker request; the identities are: %s", r.Name, names)
	case !takes(r.Kind):
		return Role{}, fmt.Errorf("%s is a %s identity, not one an agent starts as; the identities are: %s", r.Name, r.Kind, names)
	}
	return r, nil
}

func ownerStartsOnly(r Role) error {
	if k := programs.ByID(r.Backend); k.IsOpenCode() {
		return fmt.Errorf("%s is an %s identity, and %s: only the owner starts one, from Arbor's picker, so ask the owner in chat instead", cleanOneLine(r.Name, 40), k.Name, k.Warning)
	}
	return nil
}

func craftNames(roles []Role, takes func(RoleKind) bool) []string {
	var out []string
	for _, r := range roles {
		if takes(r.Kind) && !notACraft(r.Name) {
			out = append(out, r.Name)
		}
	}
	if len(out) == 0 {
		out = []string{"(none)"}
	}
	return out
}

// AgentNameTaken reports whether a name is already some agent's in Arbor's
// files, with no look at what runs (NameTaken, with no live check). It is
// what asking for a specialist checks under the lock.
func (w *Workspace) AgentNameTaken(name string, now time.Time) (bool, error) {
	return w.NameTaken(name, now, "", nil)
}

// NameTaken is the one rule for "is this agent name taken", for picking a
// specialist's name (arbor specialist request) and for approving it (y in the
// inbox) alike, so a name a request was given is never one y then refuses.
//
// A name is taken by anything that runs or can be brought back under it, in
// any project: a live agent (live says whether a tmux session of that name
// exists now; nil means no look), a project's lead or specialist, a record
// that is kept in any project's tree (RecordHoldsName: running, paused or
// stopped, not ended, killed or folded), or a request that waits (except the
// one with id except: the request being approved holds its own name). A
// finished agent's Recent card holds nothing: it can't be brought back.
func (w *Workspace) NameTaken(name string, now time.Time, except string, live func(name string) (bool, error)) (bool, error) {
	if live != nil {
		if on, err := live(name); err != nil || on {
			return on, err
		}
	}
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
	if held, err := w.recordsHold(name, projects); err != nil || held {
		return held, err
	}
	reqs, _, err := w.ListRequests()
	if err != nil {
		return false, err
	}
	for _, r := range reqs {
		if r.ID != except && r.StartsAgent() && r.Open(now) && SameAgentName(r.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

func RecordHoldsName(n *tree.Node) bool { return tree.RecordHoldsName(n) }

// TreeUnreadableError is a name check that could not read a project's saved
// agents: nobody can tell whether a record holds the name.
type TreeUnreadableError struct {
	Path string
	Err  error
}

func (e *TreeUnreadableError) Error() string {
	return "can't read " + e.Path + " (" + cleanOneLine(e.Err.Error(), 60) + "): fix its permissions, then try again"
}

func (e *TreeUnreadableError) Unwrap() error { return e.Err }

func (w *Workspace) recordsHold(name string, projects []Project) (bool, error) {
	listed := map[string]bool{}
	for _, p := range projects {
		listed[p.ID] = true
	}
	paths, err := filepath.Glob(filepath.Join(w.home, "projects", "*", "session.json"))
	if err != nil {
		return false, err
	}
	sort.Strings(paths)
	for _, path := range paths {
		holds := recordHolds
		if !listed[filepath.Base(filepath.Dir(path))] {
			holds = w.removedRecordHolds
		}
		if held, err := holds(path, name); err != nil || held {
			return held, err
		}
	}
	return false, nil
}

const maxRemovedTree = 16 << 20

func (w *Workspace) removedRecordHolds(path, name string) (bool, error) {
	held, err := savedRecordHolds(path, name)
	if err == nil {
		return held, nil
	}
	if _, logged := w.skippedTrees.LoadOrStore(path, true); !logged {
		_ = w.Append("Arbor", "Name check: skipped "+path+", a removed project's saved agents ("+cleanOneLine(err.Error(), 80)+")")
	}
	return false, nil
}

func savedRecordHolds(path, name string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Size() > maxRemovedTree {
		return false, fmt.Errorf("larger than %d bytes", maxRemovedTree)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var file struct {
		Nodes map[string]struct {
			Type        tree.NodeType   `json:"type"`
			Status      tree.NodeStatus `json:"status"`
			TmuxSession string          `json:"tmux_session"`
			EndedByYou  bool            `json:"ended_by_you"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return false, err
	}
	for _, n := range file.Nodes {
		if tree.HoldsName(n.Type, n.Status, n.TmuxSession, n.EndedByYou) && SameAgentName(n.TmuxSession, name) {
			return true, nil
		}
	}
	return false, nil
}

// recordHolds reports whether a record in the tree at path holds the
// name (RecordHoldsName). A tree that can't be read is an error: nobody can
// tell, and the caller says "try again".
func recordHolds(path, name string) (bool, error) {
	st, err := tree.Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, &TreeUnreadableError{Path: path, Err: err}
	}
	for _, n := range st.Nodes {
		if tree.RecordHoldsName(n) && SameAgentName(n.Process.TmuxSession, name) {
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
	why, err := checkSpecialistAsk(a)
	if err != nil {
		return Request{}, err
	}
	role, err := w.RequestCraft(a.Craft)
	if err != nil {
		return Request{}, err
	}
	if err := CheckSpecialistOn(role, a.Program, a.Model); err != nil {
		return Request{}, err
	}
	lock, err := w.lockRequests()
	if err != nil {
		return Request{}, err
	}
	defer lock.Release()
	p, err := w.checkSpecialistAsker(a, now)
	if err != nil {
		return Request{}, err
	}
	r := Request{
		ID: newRequestID(now), Kind: RequestSpecialist, ProjectID: p.ID, Project: p.Name,
		Lead: p.Lead, Craft: role.Name, Name: a.Name, Why: why, Created: now, State: RequestWaiting,
		Program: a.Program, Model: a.Model,
	}
	if err := w.writeRequest(r); err != nil {
		return Request{}, err
	}
	w.pruneRequests(now)
	return r, nil
}

// checkSpecialistAsk refuses a missing why or a name no agent can start
// under, and returns the why made one clean line.
func checkSpecialistAsk(a SpecialistAsk) (string, error) {
	why := cleanOneLine(a.Why, len(a.Why)+1)
	switch n := utf8.RuneCountInString(why); {
	case strings.TrimSpace(why) == "":
		return "", errors.New("say in one line why the specialist is needed (--why)")
	case n > maxWhy:
		return "", fmt.Errorf("the why (--why) is %d characters and may have at most %d; shorten it", n, maxWhy)
	case !ValidAgentName(a.Name):
		return "", fmt.Errorf("%q is not a name Arbor can start an agent under: letters, digits, - and _, starting with a letter or digit, up to 41 characters", cleanOneLine(a.Name, 60))
	}
	return why, nil
}

// checkSpecialistAsker is the part of a specialist's ask checked under the
// requests lock: the asker leads the project and has room for a request,
// and the name is neither the lead's own nor taken.
func (w *Workspace) checkSpecialistAsker(a SpecialistAsk, now time.Time) (Project, error) {
	p, err := w.checkAsker(a.ProjectID, a.Lead, now)
	if err != nil {
		return Project{}, err
	}
	if SameAgentName(a.Name, a.Lead) {
		return Project{}, fmt.Errorf("%s is your own name, so no specialist can be started under it", a.Name)
	}
	if taken, err := w.AgentNameTaken(a.Name, now); err != nil {
		return Project{}, err
	} else if taken {
		return Project{}, fmt.Errorf("the name %s is taken", a.Name)
	}
	return p, nil
}

// AskNewSpecialist writes one request for a specialist of an identity that does
// not exist yet: data is the identity's identity file, checked exactly as
// ProposeCraft checks it (checkCraftFile) and copied into craft-drafts/. The
// owner's one y installs the identity and starts the specialist. It is refused
// for everything AskSpecialist and ProposeCraft refuse (but an unknown
// identity, which is the point).
func (w *Workspace) AskNewSpecialist(a SpecialistAsk, data []byte, now time.Time) (Request, error) {
	why, err := checkSpecialistAsk(a)
	if err != nil {
		return Request{}, err
	}
	role, _, err := w.checkCraftFile(a.Craft, data)
	if err != nil {
		return Request{}, err
	}
	if err := CheckSpecialistOn(role, a.Program, a.Model); err != nil {
		return Request{}, err
	}
	lock, err := w.lockRequests()
	if err != nil {
		return Request{}, err
	}
	defer lock.Release()
	p, err := w.checkSpecialistAsker(a, now)
	if err != nil {
		return Request{}, err
	}
	if err := w.noOpenCraftNamed(role.Name, now); err != nil {
		return Request{}, err
	}
	r := Request{
		ID: newRequestID(now), Kind: RequestNewSpecialist, ProjectID: p.ID, Project: p.Name,
		Lead: p.Lead, Craft: role.Name, Name: a.Name, Why: why, Created: now, State: RequestWaiting,
		Program: a.Program, Model: a.Model,
	}
	if err := w.writeDraftAndRequest(r, data); err != nil {
		return Request{}, err
	}
	w.pruneRequests(now)
	return r, nil
}

// noOpenCraftNamed refuses a new craft whose name an open request (a
// proposed identity or a new specialist's) already carries. Under the lock.
func (w *Workspace) noOpenCraftNamed(name string, now time.Time) error {
	reqs, _, err := w.ListRequests()
	if err != nil {
		return err
	}
	for _, o := range reqs {
		if o.HasDraft() && o.Open(now) && strings.EqualFold(o.Craft, name) {
			return fmt.Errorf("an identity called %s is already waiting on the owner (%s)", name, o.ID)
		}
	}
	return nil
}

// writeDraftAndRequest copies a new identity's file into craft-drafts/ and
// writes its request; a request that can't be written leaves no draft.
func (w *Workspace) writeDraftAndRequest(r Request, data []byte) error {
	if err := w.ensureDirInsideHome(w.draftsDir()); err != nil {
		return err
	}
	if err := writeFileAtomic(w.DraftPath(r.ID), data); err != nil {
		return err
	}
	if err := w.writeRequest(r); err != nil {
		_ = os.Remove(w.DraftPath(r.ID))
		return err
	}
	return nil
}

// CraftProposal is what "arbor identity propose" hands over.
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
		return Role{}, "", fmt.Errorf("the file is %d bytes; an identity file may be at most %d", len(data), MaxCraftFile)
	case name == "" || roleSlug(name) == "" || cleanOneLine(name, 60) != name:
		return Role{}, "", errors.New("give the identity a short name with letters or digits in it (--name)")
	case notACraft(name):
		return Role{}, "", fmt.Errorf("%s is not an identity name Arbor allows", name)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	r, err := parseRole(file, text)
	if err != nil {
		return Role{}, "", fmt.Errorf("the file is not an identity Arbor can read: %w", err)
	}
	switch {
	case r.Kind != RoleAgent:
		return Role{}, "", fmt.Errorf("an identity is kind: agent, and this file says kind: %s", r.Kind)
	case r.PromptFile != "":
		return Role{}, "", errors.New("a proposed identity can't name a prompt_file: write the prompt in the file itself")
	case r.ExtraFlags != "":
		return Role{}, "", errors.New("a proposed identity can't carry extra_flags: only the owner adds flags to an identity")
	case strings.EqualFold(r.VariantOf, "Lead"):
		return Role{}, "", errors.New("an identity can't be a variant of Lead")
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
	if err := w.noOpenCraftNamed(r.Name, now); err != nil {
		return Request{}, err
	}
	req := Request{
		ID: newRequestID(now), Kind: RequestCraft, ProjectID: p.ID, Project: p.Name,
		Lead: p.Lead, Craft: r.Name, Created: now, State: RequestWaiting,
	}
	if err := w.writeDraftAndRequest(req, c.Data); err != nil {
		return Request{}, err
	}
	w.pruneRequests(now)
	return req, nil
}

// ReadDraft reads a proposed identity's file (for the inbox's details).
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
		return "", errors.New("the draft is bigger than an identity file may be")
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
		if !r.Open(now) && r.HasDraft() {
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
	if r.Kind == RequestWorker {
		if !ok || !p.CanHaveWorkers(r.Lead) {
			return fmt.Errorf("%s is no longer the lead or a specialist of %s, so its request can't be answered", cleanOneLine(r.Lead, 40), cleanOneLine(r.Project, 40))
		}
		return nil
	}
	if !ok || p.Lead == "" || !SameAgentName(p.Lead, r.Lead) {
		return fmt.Errorf("%s is no longer the lead of %s, so its request can't be answered", cleanOneLine(r.Lead, 40), cleanOneLine(r.Project, 40))
	}
	return nil
}

// DeclineRequest is n: the request ends declined (an identity's draft is removed,
// a new specialist's too).
func (w *Workspace) DeclineRequest(id string, now time.Time) (Request, error) {
	r, err := w.changeRequest(id, func(r *Request) error {
		if r.LostStart(now) {
			// Its identity is installed already: n closes it as it stands.
			r.State, r.Decided, r.Attempt, r.Note = RequestInstalled, now, "", "the owner closed it after Arbor lost track of the start"
			return nil
		}
		if err := w.answerable(*r, now); err != nil {
			return err
		}
		r.State, r.Decided, r.Note = RequestDeclined, now, ""
		return nil
	})
	if err == nil && r.HasDraft() {
		_ = os.Remove(w.DraftPath(id))
	}
	return r, err
}

// ErrChanged is the refusal of an answer to a request whose files changed
// since the owner looked at them.
var ErrChanged = errors.New("the request changed since you looked: look again")

// RequestSnapshot is a request as the owner is shown it: the request, the
// identity's facts (what it starts with), a proposed identity's whole file, and a
// hash over all of it. An answer passes the hash it was given, and is refused
// when the files say something else by then (ErrChanged).
type RequestSnapshot struct {
	Request Request
	Facts   string // "model opus · permission plan · skips permission prompts"
	Draft   string // a proposed identity's file (a new specialist's installed one, once it is in roles/)
	// CraftTaken is true for a new specialist whose identity's name an identity
	// in roles/ has by now: its y will be refused (by the install's own
	// check, so it is not part of the hash).
	CraftTaken  bool
	Hash        string
	PickProgram bool
	ModelLines  map[string]string
	EffortLines map[string]string
	SkipsOn     []string
}

// SnapshotRequest reads a request (and its draft or identity) for showing it.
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
	case RequestCraft, RequestNewSpecialist:
		draft, err := w.ReadDraft(r.ID)
		if r.Installed != "" { // its draft went into roles/: show that file
			var data []byte
			data, err = os.ReadFile(w.RolePath(r.Installed))
			draft = string(data)
		}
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
		s.Facts = requestFacts(r, role)
		s.PickProgram, s.ModelLines, s.EffortLines, s.SkipsOn = r.OwnerPicksProgram(role), role.Models, role.Efforts, role.skipsOn()
		if r.Kind == RequestNewSpecialist && r.Installed == "" {
			if roles, _, err := w.LoadRoles(); err == nil {
				_, s.CraftTaken = FindRole(roles, r.Craft)
			}
		}
	case RequestSpecialist:
		role, err := w.RequestCraft(r.Craft)
		if err != nil {
			s.Facts = "can't start: " + cleanOneLine(err.Error(), 100)
			break
		}
		s.Facts = requestFacts(r, role)
		s.PickProgram, s.ModelLines, s.EffortLines, s.SkipsOn = r.OwnerPicksProgram(role), role.Models, role.Efforts, role.skipsOn()
		if data, err := os.ReadFile(w.RolePath(role.File)); err == nil {
			roleText = string(data)
		}
	case RequestWorker:
		var role Role
		hasRole := r.Craft != ""
		if hasRole {
			var err error
			if role, err = w.RequestWorkerRole(r.Craft); err != nil {
				s.Facts = "can't start: " + cleanOneLine(err.Error(), 100)
				break
			}
			if data, err := os.ReadFile(w.RolePath(role.File)); err == nil {
				roleText = string(data)
			}
		}
		s.Facts = workerFacts(r, role, hasRole)
	}
	parts := []string{r.ID, string(r.Kind), r.ProjectID, r.Lead, r.Craft, r.Name, r.Why,
		r.Created.UTC().Format(time.RFC3339Nano), s.Facts, roleText, s.Draft, r.Installed, r.Program, r.Model}
	if r.Kind == RequestWorker {
		parts = append(parts, r.Effort, r.Task, strconv.FormatBool(r.Proven))
	}
	sum := sha256.New()
	for _, part := range parts {
		sum.Write([]byte(part))
		sum.Write([]byte{0})
	}
	s.Hash = hex.EncodeToString(sum.Sum(nil))
	return s
}

func requestFacts(r Request, role Role) string {
	role = role.withOwnLines()
	if !r.StartsSpecialist() {
		return RoleFacts(role)
	}
	program := SpecialistProgram(role, r.Program)
	if program == "" {
		return unpickedFacts(role)
	}
	on := role.On(program)
	if r.Model != "" {
		on.Model = r.Model
	}
	if asked := r.Program + r.Model; role.Backend != "" && asked == "" {
		return RoleFacts(on)
	}
	on.Model, on.Backend = OneLevelModel(program, on.Model, on.Effort), BackendClaudeCode
	return "on " + programs.ByID(program).Name + " · " + RoleFacts(on)
}

func unpickedFacts(role Role) string {
	var parts, asks []string
	skips := role.skipsOn()
	for _, id := range RoleBackends() {
		if k := programs.ByID(id); k.Allows(programs.StartIdentity) && !k.IsOpenCode() && !slices.Contains(skips, id) {
			asks = append(asks, k.Name)
		}
	}
	if len(skips) > 0 {
		skip := "skips permission prompts on any program you pick"
		if len(asks) > 0 {
			skip += " but " + strings.Join(asks, ", ")
		}
		parts = append(parts, skip)
	}
	if role.Permission != "" {
		parts = append(parts, "permission "+cleanOneLine(role.Permission, 40)+" on "+programs.ByID(BackendClaudeCode).Name)
	}
	parts = append(parts, "no program named: y asks you for the program and model ("+cleanOneLine(role.Name, 40)+" runs on any program)")
	return strings.Join(parts, " · ")
}

func (r Role) skipsOn() []string {
	var out []string
	for _, id := range RoleBackends() {
		if r.On(id).SkipPermissions && programs.ByID(id).Launch().SkipFlag != "" {
			out = append(out, id)
		}
	}
	return out
}

func OneLevelModel(program, model, effort string) string {
	l := programs.ByID(program).Launch()
	if !l.ListedEfforts || effort == "" {
		return model
	}
	for _, level := range l.HelpEfforts {
		if base, ok := strings.CutSuffix(model, "-"+level); ok && base != "" {
			return base
		}
	}
	return model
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
	add("model", OneLevelModel(r.Backend, r.Model, r.Effort))
	add("effort", r.Effort)
	add("permission", r.Permission)
	if r.SkipPermissions {
		parts = append(parts, "skips permission prompts")
	}
	if r.Backend != "" && r.Backend != BackendClaudeCode {
		on := cleanOneLine(r.Backend, 20)
		if k := programs.ByID(r.Backend); k.Known() {
			on = k.Name
		}
		parts = append(parts, "on "+on)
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
	// Closed is a stale approve or a lost start (Request.LostStart) that was
	// closed, nothing recorded and nothing started: its agent does not run, or
	// one of that name runs that Arbor did not start in the project's folder
	// (Why says which).
	Closed bool
	// Why is the plain reason a request was closed, "" when it was not.
	Why string
}

// startedHere is the check behind recording a running agent as a request's
// specialist: that an agent of that name runs in the project's folder (or one
// of its worktrees) and Arbor's own record or start marks say Arbor started
// it under that name. A running agent of the name anywhere else (inUse) is
// only a reason to refuse the name.
type startedHere = func(projectID, name string) (bool, error)

// notOursWhy is why a running agent of a request's name is not recorded.
func notOursWhy(r Request) string {
	return r.Name + " is running, but Arbor can't tell it started it for " + cleanOneLine(r.Project, 40) + " (not as an agent Arbor started in that folder), so it is not recorded as the specialist and the request is closed. If it is the specialist, stop it and have the lead ask again, or ask under another name (a name that runs can't be approved); if not, nothing is needed"
}

// ownsRunning asks whether the running agent of r's name is the one Arbor
// started for r's project.
func ownsRunning(r Request, ours startedHere) (bool, error) {
	if ours == nil {
		return false, nil
	}
	ok, err := ours(r.ProjectID, r.Name)
	if err != nil {
		return false, fmt.Errorf("Arbor can't tell whether %s was started by Arbor in %s (%s); try again", r.Name, cleanOneLine(r.Project, 40), cleanOneLine(err.Error(), 80))
	}
	return ok, nil
}

// BeginApprove is y on a specialist request. hash is the snapshot the owner
// was shown; inUse says whether an agent of that name exists now (the list
// or a tmux session). It is held as Approving with a new attempt token while
// the agent starts, so a second y (here or in another window) can't start it
// twice. A stale approve whose agent is running is recorded as started and
// nothing more starts. A name taken by now is refused, never changed.
//
// For a new specialist (RequestNewSpecialist) it first installs the identity
// from the draft the owner read, exactly as InstallCraft does, and records
// the file in Installed; an identity that took that name since is
// refused, and then nothing is installed and nothing starts.
func (w *Workspace) BeginApprove(id, hash string, now time.Time, inUse func(name string) (bool, error), ours startedHere) (ApproveResult, error) {
	var res ApproveResult
	installed := "" // the role file this approve wrote, removed when the request can't be written
	r, err := w.changeRequest(id, func(r *Request) error {
		if !r.StartsAgent() {
			return errors.New("that is not a request for a specialist")
		}
		running, err := inUse(r.Name)
		if err != nil {
			return fmt.Errorf("Arbor can't tell whether an agent called %s runs (%s); try again", r.Name, cleanOneLine(err.Error(), 80))
		}
		if r.LostStart(now) {
			// Never installs or starts from here: ResolveLostStart only
			// records or closes it.
			return ErrLostStart
		}
		if (r.Kind == RequestSpecialist || r.Kind == RequestWorker) && r.Stale(now) && r.StateAt(now) != RequestExpired && running {
			// The last approve started it and then lost track: record it, when
			// it is the agent Arbor started in this project; any other
			// agent of the name closes the request and is recorded as nothing.
			mine, err := ownsRunning(*r, ours)
			if err != nil {
				return err
			}
			if !mine {
				res.Why = notOursWhy(*r)
				r.State, r.Decided, r.Attempt, r.Note = RequestDeclined, now, "", res.Why
				res.Closed = true
				return nil
			}
			r.State, r.Outcome, r.Decided, r.Attempt, r.Note = RequestStarted, r.Name, now, "", ""
			res.AlreadyStarted = true
			return nil
		}
		if err := w.answerable(*r, now); err != nil {
			return err
		}
		s := w.snapshotOf(*r) // read once: what is installed is what was hashed
		if s.Hash != hash {
			return ErrChanged
		}
		if !ValidAgentName(r.Name) {
			return errors.New("the request names an agent Arbor can't start")
		}
		taken, err := w.NameTaken(r.Name, now, r.ID, func(string) (bool, error) { return running, nil })
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("the name %s is taken; n declines, the lead can ask again", r.Name)
		}
		if r.Kind == RequestNewSpecialist {
			beforeInstall(r.ID)
			file, err := w.installDraft(*r, s.Draft)
			if err != nil {
				return fmt.Errorf("%w; nothing was installed or started", err)
			}
			installed, r.Installed = file, file
		}
		r.State, r.Decided, r.Note, r.Attempt = RequestApproving, now, "", newToken()
		res.Attempt = r.Attempt
		return nil
	})
	switch {
	case err != nil && installed != "":
		_ = os.Remove(w.RolePath(installed)) // the request still says waiting: so does roles/
	case err == nil && installed != "":
		_ = os.Remove(w.DraftPath(id))
	}
	res.Request = r
	return res, err
}

// beforeInstall runs between the hash check and the install. Tests use it to
// rewrite the draft at that moment.
var beforeInstall = func(id string) {}

// ErrLostStart is BeginApprove's refusal of a lost start (Request.LostStart):
// only ResolveLostStart answers one.
var ErrLostStart = errors.New("Arbor lost track of this request's start; it can only be recorded or closed")

// ResolveLostStart is y on a lost start. Under the requests lock, on the
// request as read there, it refuses anything that is not a lost start, and
// checks that the identity the request says it installed is in roles/ under
// the identity's name. Then it records the agent as started when an agent of
// that name runs (inUse, the check a plain request's lost approve uses), and
// otherwise closes the request. It never installs a file or starts an agent,
// whatever the request file says, so it needs no look at the details.
func (w *Workspace) ResolveLostStart(id string, now time.Time, inUse func(name string) (bool, error), ours startedHere) (ApproveResult, error) {
	var res ApproveResult
	r, err := w.changeRequest(id, func(r *Request) error {
		if !r.LostStart(now) {
			return ErrNotLostStart
		}
		if err := w.checkInstalled(*r); err != nil {
			return err
		}
		running, err := inUse(r.Name)
		if err != nil {
			return fmt.Errorf("Arbor can't tell whether an agent called %s runs (%s); try again", r.Name, cleanOneLine(err.Error(), 80))
		}
		if running {
			mine, err := ownsRunning(*r, ours)
			if err != nil {
				return err
			}
			if mine {
				r.State, r.Outcome, r.Decided, r.Attempt, r.Note = RequestStarted, r.Name, now, "", ""
				res.AlreadyStarted = true
				return nil
			}
			res.Why = notOursWhy(*r)
			r.State, r.Decided, r.Attempt, r.Note = RequestInstalled, now, "", res.Why
			res.Closed = true
			return nil
		}
		r.State, r.Decided, r.Attempt, r.Note = RequestInstalled, now, "", "Arbor lost track of the start, and "+r.Name+" was not running"
		res.Closed = true
		return nil
	})
	res.Request = r
	return res, err
}

// ErrNotLostStart is ResolveLostStart's refusal of any other request.
var ErrNotLostStart = errors.New("that request is not a lost start: open its details first (Enter)")

// checkInstalled refuses a lost start whose installed identity is not what
// the request says: its file must be the identity's own name in roles/, exist
// as a regular file, and be an identity of that identity.
func (w *Workspace) checkInstalled(r Request) error {
	if r.Installed != roleSlug(r.Craft)+".md" || strings.ContainsAny(r.Installed, "/\\") {
		return fmt.Errorf("the request names roles/%s, which is not the file of the identity %s", cleanOneLine(r.Installed, 60), cleanOneLine(r.Craft, 40))
	}
	info, err := os.Lstat(w.RolePath(r.Installed))
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("roles/%s is not there, so the identity %s is not installed", r.Installed, cleanOneLine(r.Craft, 40))
	}
	data, err := os.ReadFile(w.RolePath(r.Installed))
	if err != nil {
		return err
	}
	role, err := parseRole(r.Installed, strings.ReplaceAll(string(data), "\r\n", "\n"))
	if err != nil || !strings.EqualFold(role.Name, r.Craft) {
		return fmt.Errorf("roles/%s is not the file of the identity %s", r.Installed, cleanOneLine(r.Craft, 40))
	}
	return nil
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
// A new specialist whose identity was installed does not wait again (its draft
// is in roles/ now): it ends installed, with why, so the lead asks again
// without --file. A request no longer held by that attempt is left alone.
// The request is returned as it is now.
func (w *Workspace) AbandonApprove(id, attempt, why string) (Request, error) {
	r, err := w.changeRequest(id, func(r *Request) error {
		if r.State != RequestApproving || attempt == "" || r.Attempt != attempt {
			return errNotThisAttempt
		}
		r.Note, r.Attempt = cleanOneLine(why, 200), ""
		r.State = RequestWaiting
		if r.Installed != "" {
			r.State = RequestInstalled
		}
		return nil
	})
	if errors.Is(err, errNotThisAttempt) {
		return r, nil
	}
	return r, err
}

// InstallCraft is y on a craft request. hash is the snapshot the owner was
// shown (the whole file). Under the lock the draft is read and checked again,
// refused when anything changed since (ErrChanged), and exactly those bytes
// are written into roles/ under the identity's name (never over a file, and
// refused when an identity has the name by now); then the draft is removed.
func (w *Workspace) InstallCraft(id, hash string, now time.Time) (Request, error) {
	return w.changeRequest(id, func(r *Request) error {
		if r.Kind != RequestCraft {
			return errors.New("that is not a proposed identity")
		}
		if err := w.answerable(*r, now); err != nil {
			return err
		}
		s := w.snapshotOf(*r) // read once: what is installed is what was hashed
		if s.Hash != hash {
			return ErrChanged
		}
		beforeInstall(r.ID)
		file, err := w.installDraft(*r, s.Draft)
		if err != nil {
			return err
		}
		_ = os.Remove(w.DraftPath(id))
		r.State, r.Outcome, r.Decided, r.Note = RequestInstalled, file, now, ""
		return nil
	})
}

// installDraft writes text, the request's draft exactly as the caller read
// and hashed it (never read again from disk), into roles/ under its identity's
// name, checked again (checkCraftFile) under the lock: never over a file, and
// refused when an identity has the name by now. It returns the file's name
// in roles/.
func (w *Workspace) installDraft(r Request, text string) (string, error) {
	_, file, err := w.checkCraftFile(r.Craft, []byte(text))
	if err != nil {
		return "", err
	}
	if err := w.ensureDirInsideHome(w.RolesDir()); err != nil {
		return "", err
	}
	f, err := os.OpenFile(w.RolePath(file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("roles/%s already exists", file)
	}
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(w.RolePath(file))
		return "", werr
	}
	return file, nil
}

// roleSlug is the file name an identity gets: lowercase letters, digits and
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
