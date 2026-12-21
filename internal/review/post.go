package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the part of the review that talks to GitHub (posting the
// findings as a pull request comment) and to the editor.

// ghTimeout is how long one gh call may run.
const ghTimeout = 30 * time.Second

// askForPR is p: look for an open pull request for the branch. The answer
// comes back as PRMsg, and then the y/n question is asked.
func (rv *State) askForPR(h Host) tea.Cmd {
	switch {
	case rv.Problem != "" || rv.Empty:
		rv.Note = "Nothing to post"
		return nil
	case rv.Posted != 0:
		rv.Note = fmt.Sprintf("Already posted on PR #%d", rv.Posted)
		return nil
	case rv.Checking || rv.Posting:
		return nil
	}
	rv.Checking = true
	rv.Note = "Looking for an open pull request..."
	id, dir, gh := rv.ID, rv.Target.Dir, h.Deps().GHBin()
	return func() tea.Msg {
		pr, err := openPR(dir, gh)
		return PRMsg{ID: id, Number: pr.number, Repo: pr.repo, Err: err}
	}
}

// ghCommand makes a gh call in dir with a clean environment: the AI key
// variables and every GIT_* variable are removed, and so are GH_REPO and
// GH_HOST, which could send the call to another repository or server than the
// folder's own. The GitHub token variables are kept: gh needs them to log in.
func ghCommand(ctx context.Context, gh, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, gh, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	cmd.Env = []string{}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !dropFromGhEnv(name) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	return cmd
}

// GHOutput runs one gh call in dir with gh's clean environment and returns
// what it printed (at most 8 MiB). A failure is gh's own message.
func GHOutput(ctx context.Context, gh, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := ghCommand(ctx, gh, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &limitWriter{w: &stdout, left: 8 << 20}, &stderr
	if err := cmd.Run(); err != nil {
		if text := strings.TrimSpace(stderr.String()); text != "" {
			err = errors.New(common.CleanLine(text, 200))
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// dropFromGhEnv reports whether a variable is kept away from gh.
func dropFromGhEnv(name string) bool {
	upper := strings.ToUpper(name)
	return slices.Contains(keys.StrippedEnv(), name) || strings.HasPrefix(upper, "GIT_") || name == "GH_REPO" || name == "GH_HOST"
}

// pullRequest is what gh said about the branch's pull request.
type pullRequest struct {
	number int    // 0 when there is none
	repo   string // owner/name from the PR's address, "" when unknown
	head   string // the commit the pull request's branch was pushed at, "" when gh did not say
}

// PRLabel names a pull request for the user: "owner/repo#7", or "PR #7" when
// the repository is not known.
func PRLabel(repo string, number int) string {
	if repo == "" {
		return fmt.Sprintf("PR #%d", number)
	}
	return fmt.Sprintf("%s#%d", repo, number)
}

// RepoFromURL gets "owner/name" out of https://host/owner/name/pull/7.
func RepoFromURL(url string) string {
	parts := strings.Split(strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://"), "/")
	if len(parts) < 3 || parts[1] == "" || parts[2] == "" {
		return ""
	}
	return common.CleanLine(parts[1]+"/"+parts[2], 80)
}

// openPR asks gh for the pull request of the branch checked out in dir. The
// number is 0 when there is none, or when it is not open.
func openPR(dir, gh string) (pullRequest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := ghCommand(ctx, gh, dir, "pr", "view", "--json", "number,state,url,headRefOid")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		switch text := strings.TrimSpace(stderr.String()); {
		case errors.Is(err, exec.ErrNotFound):
			return pullRequest{}, err
		case strings.Contains(strings.ToLower(text), "no pull requests found"):
			return pullRequest{}, nil // gh's way of saying the branch has no pull request
		case text != "":
			return pullRequest{}, errors.New("gh could not look for the pull request: " + text)
		}
		return pullRequest{}, fmt.Errorf("gh could not look for the pull request: %v", err)
	}
	var out struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		URL    string `json:"url"`
		Head   string `json:"headRefOid"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return pullRequest{}, errors.New("gh printed something unexpected")
	}
	if !strings.EqualFold(out.State, "OPEN") || out.Number <= 0 {
		return pullRequest{}, nil
	}
	return pullRequest{number: out.Number, repo: RepoFromURL(out.URL), head: out.Head}, nil
}

// HandlePR takes in the answer about the pull request: no open one gets a
// plain note, an open one gets the y/n question. rv may be nil.
func (rv *State) HandlePR(h Host, msg PRMsg) {
	if rv == nil || rv.ID != msg.ID {
		return
	}
	rv.Checking = false
	switch {
	case errors.Is(msg.Err, exec.ErrNotFound):
		rv.Note = "gh (the GitHub CLI) isn't installed, so nothing can be posted"
	case msg.Err != nil:
		rv.Note = common.CleanLine(msg.Err.Error(), 120)
	case msg.Number == 0:
		rv.Note = "No open pull request for " + common.CleanLine(rv.Target.Branch, 40)
	default:
		rv.Asking, rv.AskRepo, rv.Note = msg.Number, msg.Repo, ""
	}
	h.Notice(rv.Note)
}

// post posts the findings as a comment after the user said y, in a fenced
// block so an @name in them notifies nobody. The text goes
// through a temp file (gh pr comment --body-file), never the command line.
func (rv *State) post(h Host, number int) tea.Cmd {
	if rv.Posting || rv.Posted != 0 || number <= 0 {
		return nil
	}
	title := common.CleanLine(rv.Role.Name, 60)
	if rv.Model != "" {
		title += " (" + rv.label(", ") + ")"
	}
	body := "**Review: " + title + "**\n\n" + Fenced(CapFindings(ui.SafeText(strings.TrimSpace(rv.Findings))))
	file, err := os.CreateTemp("", "arbor-review-*.md")
	if err != nil {
		rv.Note = "Could not make a temp file: " + err.Error()
		return nil
	}
	path := file.Name()
	_, werr := file.WriteString(body)
	if cerr := file.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		rv.Note = "Could not write the temp file: " + werr.Error()
		return nil
	}
	rv.Posting, rv.Note = true, fmt.Sprintf("Posting to PR #%d...", number)
	id, dir, gh := rv.ID, rv.Target.Dir, h.Deps().GHBin()
	return func() tea.Msg {
		defer os.Remove(path)
		ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
		defer cancel()
		if err := commentFromFile(ctx, gh, dir, number, path); err != nil {
			return PostedMsg{ID: id, Number: number, Err: err}
		}
		return PostedMsg{ID: id, Number: number}
	}
}

// commentFromFile is gh pr comment N --body-file path, in dir, with gh's
// clean environment. A failure is gh's own message.
func commentFromFile(ctx context.Context, gh, dir string, number int, path string) error {
	cmd := ghCommand(ctx, gh, dir, "pr", "comment", fmt.Sprint(number), "--body-file", path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if text := strings.TrimSpace(stderr.String()); text != "" {
			err = errors.New(text)
		}
		return err
	}
	return nil
}

// HandlePosted reports the result of the post. rv may be nil.
func (rv *State) HandlePosted(h Host, msg PostedMsg) {
	if rv == nil || rv.ID != msg.ID {
		return
	}
	rv.Posting = false
	if msg.Err != nil {
		rv.Note = "Could not post: " + common.CleanLine(msg.Err.Error(), 120)
		h.Notice(rv.Note)
		return
	}
	rv.Posted = msg.Number
	rv.Note = fmt.Sprintf("Posted on PR #%d", msg.Number)
	h.Notice(rv.Note)
	_ = h.LogEvent(fmt.Sprintf("Review posted on PR #%d", msg.Number))
}

// editFindings is e: write the findings to a temp file and open it in the
// editor, for reading. The file is removed when the editor closes.
func (rv *State) editFindings(h Host) tea.Cmd {
	if rv.Problem != "" || rv.TmpFile != "" {
		return nil
	}
	file, err := os.CreateTemp("", "arbor-findings-*.md")
	if err != nil {
		rv.Note = "Could not make a temp file: " + err.Error()
		return nil
	}
	_, werr := file.WriteString(ui.SafeText(rv.Findings) + "\n")
	if cerr := file.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(file.Name())
		rv.Note = "Could not write the temp file: " + werr.Error()
		return nil
	}
	rv.TmpFile = file.Name()
	cmd := common.EditorCommand(h.EditorSetting(), rv.TmpFile)
	rv.LastEdit = cmd
	return ui.ExecProcess(cmd, func(err error) tea.Msg { return EditedMsg{Err: err} })
}

// HandleEdited removes the temp file after the editor closes. rv may be nil.
func (rv *State) HandleEdited(msg EditedMsg) {
	if rv == nil || rv.TmpFile == "" {
		return
	}
	_ = os.Remove(rv.TmpFile)
	rv.TmpFile = ""
	if msg.Err != nil {
		rv.Note = "The editor stopped with an error: " + common.CleanLine(msg.Err.Error(), 80)
	}
}
