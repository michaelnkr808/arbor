package tmuxdesk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	openCodeCopyTimeout     = 2 * time.Minute
	openCodeCleanupTimeout  = 30 * time.Second
	openCodeForkClockSlack  = 2 * time.Second
	openCodeForkLookLimit   = 8
	openCodeParentLookLines = 20
)

type programRun func(ctx context.Context, dir, program string, args ...string) (string, error)

func runProgramWith(env []string) programRun {
	return func(ctx context.Context, dir, program string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Dir = dir
		cmd.Env = env
		cmd.WaitDelay = 5 * time.Second
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			said := strings.TrimSpace(errOut.String() + " " + out.String())
			if said == "" {
				return out.String(), err
			}
			return out.String(), fmt.Errorf("%w: %s", err, cutLine(said, 200))
		}
		return out.String(), nil
	}
}

func cutLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), openCodeCleanupTimeout)
}

func (d *Desk) programRunner(o StartOptions) programRun {
	if d.runProgram != nil {
		return d.runProgram
	}
	return runProgramWith(keyEnv(startKind(o.Program).Launch()))
}

func copiesSession(o StartOptions) bool {
	return o.Fork != nil && startKind(o.Program).Learns(programs.ConversationNamed)
}

func (d *Desk) copyForFork(ctx context.Context, program string, o StartOptions) (bool, error) {
	if !copiesSession(o) {
		return false, nil
	}
	if d.OpenCodeConfigDir == "" {
		return false, errors.New("Arbor's folder for OpenCode settings is not known, so the session can't be copied")
	}
	if why := d.parentBusy(ctx, o.Fork.Pane); why != "" {
		return false, errors.New(why)
	}
	cctx, cancel := context.WithTimeout(ctx, openCodeCopyTimeout)
	defer cancel()
	if err := copyOpenCodeSession(cctx, d.programRunner(o), program, o.Dir, d.OpenCodeConfigDir, o.Fork.From, o.SessionID); err != nil {
		return false, err
	}
	return true, nil
}

func (d *Desk) parentBusy(ctx context.Context, pane string) string {
	if pane == "" {
		return ""
	}
	screen, err := d.CapturePaneByID(ctx, pane, openCodeParentLookLines)
	if err != nil {
		return "Arbor can't read the screen of the OpenCode agent it branches from, so its session is not copied: " + cutLine(err.Error(), 120)
	}
	switch why := OpenCodeNotIdle(screen); why {
	case "", OpenCodeDraftWhy:
		return ""
	case OpenCodeWorkingWhy:
		return "The OpenCode agent it branches from is working right now, so its session is not copied; branch it once it is idle"
	default:
		return "The OpenCode agent it branches from is not idle at its box (" + why + "), so its session is not copied; branch it once it is idle"
	}
}

func (d *Desk) dropCopy(ctx context.Context, program string, o StartOptions, startErr error) error {
	cctx, cancel := cleanupContext(ctx)
	defer cancel()
	if _, err := d.programRunner(o)(cctx, o.Dir, program, "session", "delete", "--standalone", o.SessionID); err != nil {
		return fmt.Errorf("the copy, %s, could not be deleted, so it is left in OpenCode's list (opencode session list); start failed: %w", o.SessionID, startErr)
	}
	return startErr
}

func copyOpenCodeSession(ctx context.Context, run programRun, program, dir, scratch, from, to string) error {
	if !OpenCodeSessionID(from) || !OpenCodeSessionID(to) {
		return fmt.Errorf("an OpenCode session is copied only from a session id of Arbor's to a new one")
	}
	began := time.Now()
	out, err := run(ctx, dir, program, "api", "--standalone", "session.fork", "--param", "sessionID="+from, "-d", "{}")
	fork, named := forkedID(out, from)
	if err != nil || !named {
		return lostFork(ctx, run, program, dir, from, began, forkFailure(from, out, err))
	}
	exported, exportErr := run(ctx, dir, program, "session", "export", "--standalone", fork)
	cctx, cancel := cleanupContext(ctx)
	_, deleteErr := run(cctx, dir, program, "session", "delete", "--standalone", fork)
	cancel()
	switch {
	case exportErr != nil && deleteErr != nil:
		return fmt.Errorf("OpenCode's fork %s could not be deleted, so it is left in OpenCode's list (opencode session list); it could not be exported either (%s): %w", fork, cutLine(exportErr.Error(), 50), deleteErr)
	case exportErr != nil:
		return fmt.Errorf("OpenCode could not export its fork of session %s: %w", from, exportErr)
	case deleteErr != nil:
		return fmt.Errorf("OpenCode could not delete its fork %s, so it is left in OpenCode's list (opencode session list); nothing was started: %w", fork, deleteErr)
	}
	data, err := retargetOpenCodeExport([]byte(exported), fork, to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(scratch, 0o700); err != nil {
		return fmt.Errorf("the folder for the copy of the OpenCode session can't be made: %w", err)
	}
	f, err := os.CreateTemp(scratch, ".copy-*.json")
	if err != nil {
		return fmt.Errorf("the copy of the OpenCode session can't be written: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("the copy of the OpenCode session can't be written: %w", err)
	}
	out, err = run(ctx, dir, program, "session", "import", "--standalone", "--directory", dir, f.Name())
	if err != nil {
		return fmt.Errorf("OpenCode could not import the copy of session %s: %w", from, err)
	}
	if !strings.Contains(out, "Imported session: "+to) {
		return fmt.Errorf("OpenCode did not import the copy of session %s as %s: %s", from, to, cutLine(out, 160))
	}
	return nil
}

func forkedID(out, from string) (string, bool) {
	var forked struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(out), &forked) != nil || !OpenCodeSessionID(forked.Data.ID) || forked.Data.ID == from {
		return "", false
	}
	return forked.Data.ID, true
}

func forkFailure(from, out string, err error) string {
	if err != nil {
		return fmt.Sprintf("OpenCode's fork of session %s failed (%s)", from, cutLine(err.Error(), 70))
	}
	return fmt.Sprintf("OpenCode's answer to the fork of session %s names no new session (%s)", from, cutLine(out, 120))
}

func lostFork(ctx context.Context, run programRun, program, dir, from string, began time.Time, what string) error {
	cctx, cancel := cleanupContext(ctx)
	defer cancel()
	forks, err := forksSince(cctx, run, program, dir, from, began)
	switch {
	case err != nil:
		return fmt.Errorf("a fork OpenCode may have made is left in its list (opencode session list), titled \"(fork #N)\"; nothing was started: %s, and Arbor could not look for it (%s)", cutLine(what, 120), cutLine(err.Error(), 60))
	case len(forks) == 0:
		return fmt.Errorf("OpenCode's list of this project's sessions (opencode session list) shows no fork of it, and nothing was started: %s", cutLine(what, 100))
	case len(forks) > 1:
		return fmt.Errorf("%d forks left, none deleted (opencode session list): %s; nothing was started: %s", len(forks), listForks(forks), cutLine(what, 100))
	}
	if _, err := run(cctx, dir, program, "session", "delete", "--standalone", forks[0]); err != nil {
		return fmt.Errorf("the fork %s it made could not be deleted, so it is left in OpenCode's list (opencode session list; %s); nothing was started: %s", forks[0], cutLine(err.Error(), 50), cutLine(what, 100))
	}
	return fmt.Errorf("%s; the fork %s it made was found in its list and deleted, and nothing was started", what, forks[0])
}

func listForks(forks []string) string {
	const shown = 3
	if len(forks) <= shown {
		return strings.Join(forks, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(forks[:shown], ", "), len(forks)-shown)
}

func forksSince(ctx context.Context, run programRun, program, dir, from string, began time.Time) ([]string, error) {
	out, err := run(ctx, dir, program, "session", "list", "--standalone", "--format", "json")
	if err != nil {
		return nil, err
	}
	var listed []struct {
		ID      string `json:"id"`
		Created int64  `json:"created"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &listed); err != nil {
		return nil, fmt.Errorf("its list can't be read: %w", err)
	}
	since := began.Add(-openCodeForkClockSlack).UnixMilli()
	var forks []string
	looked := 0
	for _, s := range listed {
		if s.ID == from || s.Created < since || !OpenCodeSessionID(s.ID) {
			continue
		}
		if looked++; looked > openCodeForkLookLimit {
			return nil, errors.New("too many new sessions to look through")
		}
		exported, err := run(ctx, dir, program, "session", "export", "--standalone", s.ID)
		if err != nil {
			return nil, err
		}
		var top struct {
			Info struct {
				ID   string `json:"id"`
				Fork struct {
					SessionID string `json:"sessionID"`
				} `json:"fork"`
			} `json:"info"`
		}
		if json.Unmarshal([]byte(exported), &top) == nil && top.Info.ID == s.ID && top.Info.Fork.SessionID == from {
			forks = append(forks, s.ID)
		}
	}
	return forks, nil
}

func retargetOpenCodeExport(exported []byte, fork, to string) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(exported, &top); err != nil {
		return nil, fmt.Errorf("OpenCode's export of its fork can't be read: %w", err)
	}
	var info map[string]json.RawMessage
	if err := json.Unmarshal(top["info"], &info); err != nil || len(top["messages"]) == 0 {
		return nil, errors.New("OpenCode's export of its fork has no session and messages in it")
	}
	var id string
	if json.Unmarshal(info["id"], &id) != nil || id != fork {
		return nil, fmt.Errorf("OpenCode's export of its fork %s is of another session", fork)
	}
	info["id"], _ = json.Marshal(to)
	delete(info, "fork")
	var err error
	if top["info"], err = json.Marshal(info); err != nil {
		return nil, err
	}
	return json.Marshal(top)
}
