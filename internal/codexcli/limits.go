package codexcli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// Window is how much of one subscription usage window is used.
type Window struct {
	UsedPercent int       // 0 to 100 (it can pass 100 when the limit is hit)
	Minutes     int       // the window's length; 0 if Codex did not say
	ResetsAt    time.Time // zero if Codex did not say
}

// Limits is what Codex reports about the subscription's rate limits.
type Limits struct {
	// Primary is the short window (5 hours on the plans seen so far) and
	// Secondary the long one (a week). Either is nil if Codex left it out.
	Primary, Secondary *Window
	Plan               string // "plus", "pro", ... ; may be empty
}

// Near reports whether either window is at or above percent used. A window
// Codex left out does not count.
func (l Limits) Near(percent int) bool {
	for _, w := range []*Window{l.Primary, l.Secondary} {
		if w != nil && w.UsedPercent >= percent {
			return true
		}
	}
	return false
}

// Label words a window's length for display: "week", "5 hours".
func (w Window) Label() string {
	switch {
	case w.Minutes == 10080:
		return "week"
	case w.Minutes <= 0:
		return "usage"
	case w.Minutes == 1440:
		return "day"
	case w.Minutes%1440 == 0:
		return fmt.Sprintf("%d days", w.Minutes/1440)
	case w.Minutes%60 == 0:
		if w.Minutes == 60 {
			return "hour"
		}
		return fmt.Sprintf("%d hours", w.Minutes/60)
	}
	return fmt.Sprintf("%d min", w.Minutes)
}

// Short is Label in as few characters as the narrow Home pane needs: "week",
// "5h", "1d", "45m".
func (w Window) Short() string {
	switch {
	case w.Minutes == 10080:
		return "week"
	case w.Minutes <= 0:
		return "usage"
	case w.Minutes%1440 == 0:
		return fmt.Sprintf("%dd", w.Minutes/1440)
	case w.Minutes%60 == 0:
		return fmt.Sprintf("%dh", w.Minutes/60)
	}
	return fmt.Sprintf("%dm", w.Minutes)
}

// wireLimits is the part of the account/rateLimits/read answer that is used.
type wireLimits struct {
	RateLimits wireSet `json:"rateLimits"`
	// ByLimitID holds one set per limit id. The "codex" entry is the
	// subscription's own; the plain rateLimits may describe another limit.
	ByLimitID map[string]wireSet `json:"rateLimitsByLimitId"`
}

type wireSet struct {
	Primary   *wireWindow `json:"primary"`
	Secondary *wireWindow `json:"secondary"`
	PlanType  string      `json:"planType"`
}

// pick is the set to show: the "codex" entry when the answer has one, else
// the plain rateLimits.
func (w wireLimits) pick() wireSet {
	if s, ok := w.ByLimitID["codex"]; ok {
		return s
	}
	return w.RateLimits
}

type wireWindow struct {
	UsedPercent *float64 `json:"usedPercent"`
	Minutes     *int     `json:"windowDurationMins"`
	ResetsAt    *int64   `json:"resetsAt"`
}

func (w *wireWindow) window() *Window {
	if w == nil || w.UsedPercent == nil {
		return nil
	}
	out := &Window{UsedPercent: int(*w.UsedPercent + 0.5)}
	if w.Minutes != nil {
		out.Minutes = *w.Minutes
	}
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		out.ResetsAt = time.Unix(*w.ResetsAt, 0)
	}
	return out
}

// wireReply is one line the app server prints: an answer (has an id) or a
// notification (has a method).
type wireReply struct {
	ID     *int            `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// The requests, one JSON object per line. The ids are what the answers are
// matched on.
const (
	limitsInit        = `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"arbor","version":"0"}}}`
	limitsInitialized = `{"method":"initialized"}`
	limitsRead        = `{"id":2,"method":"account/rateLimits/read"}`
)

// Limits asks Codex for the subscription's rate-limit windows. It starts a
// private "codex app-server" (about half a second), sends one read-only
// request over its standard input and output, and stops it. No model runs and
// no turn is spent; the program itself fetches the figure, Arbor makes no
// network call. The environment is stripped like every other call.
func (c *Client) Limits(ctx context.Context) (Limits, error) {
	if !c.Available() {
		return Limits{}, ErrNotInstalled
	}
	ctx, cancel := context.WithTimeout(ctx, c.QuickTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, c.Bin, "app-server")
	cmd.Env = cleanEnv()
	cmd.WaitDelay = time.Second // after the stop signal below, kill a server that ignores it
	stderr := &tailBuffer{max: maxOutput}
	cmd.Stderr = stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return Limits{}, &Error{Op: "app-server", Cause: err}
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Limits{}, &Error{Op: "app-server", Cause: err}
	}
	// The polite stop: closing its standard input makes the server exit by
	// itself. Go kills it only if it is still there a second later.
	cmd.Cancel = func() error { return in.Close() }
	if err := cmd.Start(); err != nil {
		return Limits{}, &Error{Op: "app-server", Cause: err}
	}
	// Whatever happens, the server is stopped and reaped.
	defer func() {
		_ = in.Close()
		_ = cmd.Wait() // returns once it exited, or after the kill
	}()

	fail := func(cause error) (Limits, error) {
		return Limits{}, &Error{
			Op:       "app-server",
			Text:     cleanStderr(stderr.data),
			TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded),
			Canceled: errors.Is(ctx.Err(), context.Canceled),
			Cause:    cause,
		}
	}
	for _, line := range []string{limitsInit, limitsInitialized, limitsRead} {
		if _, err := fmt.Fprintln(in, line); err != nil {
			return fail(err)
		}
	}

	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), maxOutput)
	for sc.Scan() {
		var r wireReply
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.ID == nil {
			continue // a notification
		}
		if *r.ID == 1 && r.Error != nil { // initialize was refused
			return fail(errors.New(r.Error.Message))
		}
		if *r.ID != 2 {
			continue // the answer to initialize
		}
		if r.Error != nil {
			return fail(errors.New(r.Error.Message))
		}
		var w wireLimits
		if err := json.Unmarshal(r.Result, &w); err != nil {
			return fail(err)
		}
		set := w.pick()
		return Limits{
			Primary:   set.Primary.window(),
			Secondary: set.Secondary.window(),
			Plan:      set.PlanType,
		}, nil
	}
	if err := sc.Err(); err != nil {
		return fail(err)
	}
	return fail(errors.New("the app server ended without answering"))
}
