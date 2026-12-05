// Package review is the review action: R on a branch.
//
// The idea in plain words: you finished (or an agent finished) some work on a
// branch, and you want a second pair of eyes before it is merged. R asks which
// reviewer role to use, hands the branch's changes to that role's model, shows
// what it found in the right pane, and, if the branch has an open pull
// request, can post the findings there as a comment (after a y/n).
//
// Two ways to run a review:
//   - A role on the codex backend runs "codex exec review --base <branch>",
//     which makes Codex read the repository itself. Codex does not accept
//     extra instructions together with --base, so the role's prompt is not
//     used on this path.
//   - A role on the claudecode backend gets the diff (built with hardened
//     git, see git.go) as one message, with the role's prompt as the system
//     prompt, through the same provider code the summaries use.
//
// The findings live in memory only. The daily log gets the role's name and the
// branch, never a word of the findings.
//
// Both the agent actions (internal/agentops) and the Agents view start a
// review, so it is a package of its own that neither owns and that imports
// neither. The shell owns the one *State (nil when no review is open), because
// whichever view is showing, the review pane takes over the right pane. The
// State never stores a Host; every method that needs the shell takes it as the
// first argument, so tests can pass a fake.
package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/llm/headless"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Host is what the review asks of the shell. Only what the review really
// needs is listed, one line at a time, so the list of what review depends on
// stays honest.
type Host interface {
	// Notice shows a one-off message in the status bar.
	Notice(text string)
	// LogEvent writes a line to the daily log.
	LogEvent(text string) error
	// Workspace is the Arbor home, where the review roles are.
	Workspace() *workspace.Workspace
	// PaneSize is the inner width and height of the right pane.
	PaneSize() (width, height int)
	// Spinner is the status spinner's current frame.
	Spinner() string
	// UserHome is the user's home folder, to expand ~ in a prompt file's path.
	UserHome() string
	// EditorSetting is the editor chosen in Settings, "" for the default.
	EditorSetting() string
	// NextID gives each review its own number, so a late answer for a review
	// that was closed can be told apart from the current one.
	NextID() int
	// Deps are the programs the review runs (replaced in tests).
	Deps() Deps
	// ModelSetting is the model chosen in Settings for a provider, "" for none.
	ModelSetting(provider string) string
	// NewProvider builds the provider a non-Codex review runs on.
	NewProvider(provider, model, effort string) (llm.Provider, error)
	// ClaudeMissing and CodexMissing are the plain-words problems when the
	// program is not installed.
	ClaudeMissing() error
	CodexMissing() error
}

// reviewAsk is the sentence that ends the message sent to a model.
const reviewAsk = "Review this change. Report concrete problems with file:line."

// defaultPrompt is the system prompt of a role that has none.
const defaultPrompt = "You are a careful code reviewer. Look for bugs, missing tests and risky changes. Say what is wrong and where, and leave out style nitpicks."

// MaxPrompt is how much of a role's prompt file is read.
const MaxPrompt = 64 << 10

// Phase says what the review action is doing.
type Phase int

const (
	Picking Phase = iota // the role picker is open
	Running              // a review is in flight
	Shown                // the findings (or a failure) are in the right pane
)

// State is the one review in progress. The shell holds a *State that is nil
// when there is none. The fields are exported because the shell's tests look
// at them; production code outside this package only calls the methods.
type State struct {
	Phase  Phase
	Target Target

	// The picker.
	Roles  []workspace.Role
	Cursor int

	// The running review.
	Role   workspace.Role
	ID     int
	Cancel context.CancelFunc

	// The result. Findings is kept in memory only.
	Findings string
	Problem  string // why the review failed
	Empty    bool   // the reviewer returned nothing, so there is nothing to post
	Scroll   int

	// Posting to the pull request.
	Checking bool   // looking for the pull request
	Asking   int    // the PR number the y/n question is about, 0 for none
	AskRepo  string // that PR's repository as owner/name, "" when unknown
	Posting  bool   // a comment is being posted
	Posted   int    // the PR number the comment was posted to, 0 for none
	Note     string

	// The editor hand-off.
	TmpFile  string
	LastEdit *exec.Cmd // kept so tests can look at the command
}

// Deps are the programs the review runs, replaceable in tests.
type Deps struct {
	Codex func() *codexcli.Client // nil means codexcli.New()
	GH    string                  // the GitHub CLI; "" means "gh"
}

// CodexClient is the Codex client to use.
func (d Deps) CodexClient() *codexcli.Client {
	if d.Codex != nil {
		return d.Codex()
	}
	return codexcli.New()
}

// GHBin is the GitHub CLI program name.
func (d Deps) GHBin() string {
	if d.GH != "" {
		return d.GH
	}
	return "gh"
}

// ---- messages ----

// TargetMsg is the answer to "what branch is that folder on?".
type TargetMsg struct {
	Target Target
	Err    error
}

// DoneMsg arrives when a review has finished or failed.
type DoneMsg struct {
	ID   int
	Text string
	Err  error
	Note string // a side note, such as a Codex session that could not be deleted
}

// PRMsg is the answer to "does this branch have an open pull request?".
type PRMsg struct {
	ID     int
	Number int    // 0 when there is none
	Repo   string // owner/name, "" when gh did not say
	Err    error
}

// PostedMsg is the result of posting the comment.
type PostedMsg struct {
	ID     int
	Number int
	Err    error
}

// EditedMsg arrives when the editor opened on the findings has closed.
type EditedMsg struct{ Err error }

// ---- starting ----

// TargetCmd looks at a folder's branch in a command (git calls never run
// inside Update). The picker opens when the TargetMsg comes back.
func TargetCmd(dir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), TargetTimeout)
		defer cancel()
		t, err := ResolveTarget(ctx, dir)
		return TargetMsg{Target: t, Err: err}
	}
}

// HandleTarget opens the picker once the branch is known. cur is the review
// already open (nil for none); the State to keep is returned.
func HandleTarget(h Host, cur *State, msg TargetMsg) (*State, tea.Cmd) {
	if cur != nil {
		return cur, nil
	}
	if msg.Err != nil {
		h.Notice("Can't review: " + common.CleanLine(msg.Err.Error(), 160))
		return nil, nil
	}
	roles := Roles(h.Workspace())
	if len(roles) == 0 {
		h.Notice("No review roles. Add one in Settings, Roles tab (n, then 3)")
		return nil, nil
	}
	return &State{Phase: Picking, Target: msg.Target, Roles: roles}, nil
}

// Roles are the roles of kind review, the built-in Reviewer first.
func Roles(ws *workspace.Workspace) []workspace.Role {
	all, _, err := ws.LoadRoles()
	if err != nil {
		return nil
	}
	var first, rest []workspace.Role
	for _, r := range all {
		switch {
		case r.Kind != workspace.RoleReview:
		case strings.EqualFold(r.Name, "Reviewer"):
			first = append(first, r)
		default:
			rest = append(rest, r)
		}
	}
	return append(first, rest...)
}

// Refusal is why a role can't run a review here, or "".
func Refusal(r workspace.Role) string {
	name := common.CleanLine(r.Name, 24)
	switch {
	case !workspace.CanDo(r.Backend, workspace.RoleReview):
		return name + ": backend can't do this (" + common.BackendName(r.Backend) + " can't review)"
	case r.Backend != workspace.BackendCodex && providerID(r.Backend) == "":
		return name + " uses " + common.BackendName(r.Backend) + ", which can't run reviews here yet"
	case r.PlaceholderLeft():
		return workspace.PlaceholderRefusal(name)
	}
	return ""
}

// providerID is the provider that runs a review on this backend, or "" when
// the backend has none (Codex has its own path).
func providerID(backend string) string {
	switch backend {
	case workspace.BackendClaudeCode:
		return keys.ClaudeCode
	}
	return ""
}

// IsLinkedWorktree reports whether dir is a linked git worktree: its ".git" is
// a file that points at the main repository, not a folder.
func IsLinkedWorktree(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && info.Mode().IsRegular()
}

// ---- who has the keyboard ----

// PickerOpen reports whether the role picker has the keyboard.
func (rv *State) PickerOpen() bool { return rv != nil && rv.Phase == Picking }

// HasKeys reports whether the review has the keyboard: a review is modal.
func (rv *State) HasKeys() bool { return rv != nil }

// ---- running ----

// Start runs the chosen role. A role that can't run is refused with its
// reason (shown as a notice, and put in *reason when that is not nil) and the
// picker stays open.
func (rv *State) Start(h Host, role workspace.Role, reason *string) tea.Cmd {
	refuse := func(text string) tea.Cmd {
		h.Notice(text)
		if reason != nil {
			*reason = text
		}
		return nil
	}
	if text := Refusal(role); text != "" {
		return refuse(text)
	}
	ctx, cancel := context.WithCancel(context.Background())
	id, target := h.NextID(), rv.Target

	var cmd tea.Cmd
	if role.Backend == workspace.BackendCodex {
		client := h.Deps().CodexClient()
		if !client.Available() {
			cancel()
			return refuse(h.CodexMissing().Error())
		}
		cmd = codexCmd(ctx, client, id, role, target)
	} else {
		p, err := provider(h, role)
		if err != nil {
			cancel()
			return refuse(common.CleanLine(err.Error(), 160))
		}
		cmd = headlessCmd(ctx, p, id, systemPrompt(h, role), target)
	}
	rv.Phase, rv.Role, rv.ID, rv.Cancel = Running, role, id, cancel
	h.Notice("Reviewing with " + common.CleanLine(role.Name, 30) + "...")
	return cmd
}

// provider builds the provider a non-Codex review role runs on.
func provider(h Host, role workspace.Role) (llm.Provider, error) {
	id := providerID(role.Backend)
	name := keys.DisplayName(id)
	model := role.Model
	if model == "" {
		model = h.ModelSetting(id)
	}
	if model == "" {
		model = keys.DefaultModel(id)
	}
	p, err := h.NewProvider(id, model, role.Effort)
	switch {
	case errors.Is(err, headless.ErrNotInstalled):
		return nil, h.ClaudeMissing()
	case err != nil:
		return nil, fmt.Errorf("Could not start %s: %v", name, err)
	}
	return p, nil
}

// systemPrompt is the role's prompt: its body, its prompt_file, or (a variant,
// with both) the file, a blank line, then the body; else a plain default.
func systemPrompt(h Host, role workspace.Role) string {
	text := role.Prompt
	if role.PromptFile != "" {
		base := common.ReadHead(common.ExpandHome(role.PromptFile, h.UserHome()), MaxPrompt)
		text = workspace.CombinePrompt(base, role.Prompt)
	}
	if strings.TrimSpace(text) == "" {
		return defaultPrompt
	}
	return strings.TrimSpace(text)
}

// codexCmd runs "codex exec review --base" and then deletes the saved thread
// the review left behind. Only the id this call's own review returned is ever
// deleted.
func codexCmd(ctx context.Context, client *codexcli.Client, id int, role workspace.Role, t Target) tea.Cmd {
	return func() tea.Msg {
		res, err := client.ReviewFull(ctx, codexcli.ReviewOptions{
			Dir: t.Dir, Base: t.Base, Model: role.Model, Effort: role.Effort,
		})
		return DoneMsg{ID: id, Text: res.Text, Err: err, Note: deleteThread(client, res.ThreadID)}
	}
}

// headlessCmd builds the diff and sends it, as one request, to the provider
// with the role's prompt as the system prompt.
func headlessCmd(ctx context.Context, p llm.Provider, id int, system string, t Target) tea.Cmd {
	return func() tea.Msg {
		diff, _, err := BuildDiff(ctx, t)
		if err != nil {
			return DoneMsg{ID: id, Err: err}
		}
		req := llm.Request{
			System:       system,
			Conversation: llm.FromHistory([]llm.Turn{{Role: string(llm.RoleUser), Text: message(diff)}}),
			OneShot:      true, // no saved session is left behind
		}
		text, err := collectReply(ctx, p.Stream(ctx, req))
		return DoneMsg{ID: id, Text: text, Err: err}
	}
}

// message is the user message: the diff, then the request.
func message(diff string) string {
	return strings.TrimRight(diff, "\n") + "\n\n" + reviewAsk
}

// HandleDone takes in a finished review. A result for a review that was
// cancelled or closed (its id is no longer the current one) is dropped. rv
// may be nil.
func (rv *State) HandleDone(h Host, msg DoneMsg) tea.Cmd {
	if rv == nil || rv.Phase != Running || rv.ID != msg.ID {
		return nil
	}
	if rv.Cancel != nil {
		rv.Cancel() // releases the context's resources
	}
	rv.Phase, rv.Cancel = Shown, nil
	rv.Note = msg.Note
	h.Notice("Review finished") // replaces "Reviewing with ..."
	if msg.Err != nil {
		rv.Problem = common.CleanLine(msg.Err.Error(), 400)
		return nil
	}
	rv.Findings = strings.TrimSpace(msg.Text)
	if rv.Findings == "" {
		rv.Findings, rv.Empty = "(The reviewer returned no findings.)", true
	}
	// Names only: the role and the branch, never the findings.
	if err := h.LogEvent("Review " + common.Quoted(rv.Role.Name) + " ran on " + common.CleanLine(rv.Target.Branch, 80)); err != nil {
		rv.Note = "The review is shown, but writing the log failed"
	}
	return nil
}

// Close stops a running review and removes the findings' temp file. Cancelling
// the context kills the process behind it. The shell then forgets the State.
// rv may be nil.
func (rv *State) Close() {
	if rv == nil {
		return
	}
	if rv.Cancel != nil {
		rv.Cancel()
	}
	if rv.TmpFile != "" {
		_ = os.Remove(rv.TmpFile)
	}
}
