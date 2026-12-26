package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"syscall"
	"time"
)

const cardBackground = "bg"

type Parked struct {
	Job       string
	PID       int
	Elsewhere error
}

func (c Card) Background() bool { return c.Kind == cardBackground || c.Kind == kindBackground }

func (c Card) Runs(job string) bool { return job != "" && c.Background() && c.JobID == job }

func CardState(status string) (State, bool) {
	s, _ := neutralState("", status, "")
	return s, s != StateUnknown
}

func AtRest(s State) State {
	if s == StateDone || s == StateStopped {
		return StateIdle
	}
	return s
}

func backgroundState(state, status, waitingFor string) (State, string) {
	switch status {
	case "busy", "waiting":
		return neutralState("", status, waitingFor)
	case "", "idle":
		if state == "blocked" {
			return StateIdle, ""
		}
	}
	return neutralState(state, status, waitingFor)
}

var (
	backgroundEndWait  = 15 * time.Second
	backgroundEndEvery = 200 * time.Millisecond
)

func SetBackgroundEndWait(wait, every time.Duration) (restore func()) {
	oldWait, oldEvery := backgroundEndWait, backgroundEndEvery
	backgroundEndWait, backgroundEndEvery = wait, every
	return func() { backgroundEndWait, backgroundEndEvery = oldWait, oldEvery }
}

var backgroundID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

var ErrBackgroundUnread = errors.New("claude did not list its background sessions")

func (c *Client) ListWithBackground(ctx context.Context, opts ListOptions) (sessions, background []Session, err error) {
	out, err := c.listed(ctx, opts)
	if err != nil {
		return nil, nil, err
	}
	return parseListed(out)
}

func (c *Client) StopBackground(ctx context.Context, id string, ps ProcStartFunc) error {
	if !backgroundID.MatchString(id) {
		return errors.New("Arbor does not know the background session's id")
	}
	if ps == nil {
		ps = PSStart
	}
	s, found, err := c.background(ctx, id)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBackgroundUnread, err)
	}
	if !found || s.PID <= 1 && (s.State == StateDone || s.State == StateFailed || s.State == StateStopped) {
		return nil
	}
	start := ""
	if s.PID > 1 {
		start, _ = ps(s.PID)
	}
	_, stopErr := c.run(ctx, c.Timeout, "", "stop", id)
	deadline := time.Now().Add(backgroundEndWait)
	for {
		if !SameProcess(s.PID, start, ps) {
			now, found, err := c.background(ctx, id)
			if err == nil && (!found || now.PID <= 1) || err != nil && start != "" {
				return nil
			}
			if err == nil && now.PID != s.PID {
				s.PID = now.PID
				start, _ = ps(now.PID)
			}
		}
		switch {
		case stopErr != nil:
			return stopErr
		case ctx.Err() != nil:
			return ctx.Err()
		case time.Now().After(deadline):
			return errors.New("it was asked to stop but still runs")
		}
		time.Sleep(backgroundEndEvery)
	}
}

func (c *Client) BackgroundRuns(ctx context.Context, id string) (bool, error) {
	s, found, err := c.background(ctx, id)
	return found && s.PID > 1, err
}

func (c *Client) background(ctx context.Context, id string) (s Session, found bool, err error) {
	_, background, err := c.ListWithBackground(ctx, ListOptions{All: true})
	if err != nil {
		return s, false, err
	}
	for _, b := range background {
		if b.ID != id {
			continue
		}
		if found {
			return s, false, fmt.Errorf("claude lists more than one background session %s", id)
		}
		s, found = b, true
	}
	return s, found, nil
}

type Went struct {
	Next string
	Here bool

	moved time.Time
	at    int64
	file  os.FileInfo
}

func WentOn(path string) (next string, here bool) {
	w := Went{}.Read(path)
	return w.Next, w.Here
}

func (w Went) Read(path string) Went {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Went{}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return Went{}
	}
	if w.file == nil || !os.SameFile(w.file, info) || info.Size() < w.at {
		w = Went{}
	}
	w.file = info
	if info.Size() == w.at {
		return w
	}
	r := bufio.NewReaderSize(io.NewSectionReader(f, w.at, info.Size()-w.at), wentOnLine)
	for {
		line, err := r.ReadSlice('\n')
		if err == nil {
			w.at += int64(len(line))
			w.take(line)
			continue
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return w
		}
		message := w.Next != "" && longMessage(line)
		size := int64(len(line))
		for errors.Is(err, bufio.ErrBufferFull) {
			line, err = r.ReadSlice('\n')
			size += int64(len(line))
		}
		if err != nil {
			return w
		}
		w.at += size
		if message {
			w.Next, w.Here = "", true
		}
	}
}

const wentOnLine = 64 << 10

func longMessage(start []byte) bool {
	own := bytes.Contains(start, []byte(`"isMeta":true`)) || bytes.Contains(start, []byte(`"isSidechain":true`))
	return !own && (bytes.Contains(start, []byte(`"type":"user"`)) || bytes.Contains(start, []byte(`"type":"assistant"`)))
}

func (w *Went) take(line []byte) {
	if w.Next == "" && !bytes.Contains(line, []byte(`"continued-in"`)) {
		return
	}
	var l struct {
		Type      string    `json:"type"`
		Next      string    `json:"continuedInSessionId"`
		Meta      bool      `json:"isMeta"`
		Sidechain bool      `json:"isSidechain"`
		When      time.Time `json:"timestamp"`
	}
	if json.Unmarshal(line, &l) != nil {
		return
	}
	switch l.Type {
	case "continued-in":
		if backgroundID.MatchString(l.Next) {
			w.Next, w.Here, w.moved = l.Next, false, l.When
		}
	case "user", "assistant":
		late := !l.When.IsZero() && !l.When.After(w.moved)
		if w.Next != "" && !l.Meta && !l.Sidechain && !late {
			w.Next, w.Here = "", true
		}
	}
}
