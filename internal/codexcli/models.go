package codexcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const (
	defaultModelsTimeout = 5 * time.Second
	maxModelsOutput      = 2 << 20
	maxModelNames        = 50
	maxModelNameLength   = 64
	maxDisplayLength     = 64
	maxEffortLength      = 16
)

var (
	ErrModelsTooLarge = errors.New("the model list was larger than 2 MiB")
	ErrNoModels       = errors.New("the model list had no usable entries")
)

type capWriter struct {
	buf  bytes.Buffer
	max  int
	over bool
	stop func()
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.over {
		return len(p), nil
	}
	if w.buf.Len()+len(p) > w.max {
		w.over = true
		w.stop()
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}

var withModelsLimit = context.WithTimeout

func (c *Client) BundledModels(ctx context.Context) ([]string, error) {
	return c.readModels(ctx, "debug", "models", "--bundled")
}

func (c *Client) readModels(ctx context.Context, args ...string) ([]string, error) {
	if !c.Available() {
		return nil, ErrNotInstalled
	}
	timeout := c.ModelsTimeout
	if timeout <= 0 {
		timeout = defaultModelsTimeout
	}
	ctx, cancel := withModelsLimit(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, c.Bin, args...)
	cmd.Env = cleanEnv()
	cmd.WaitDelay = time.Second
	out := &capWriter{max: maxModelsOutput, stop: cancel}
	cmd.Stdout = out
	stderr := &tailBuffer{max: maxOutput}
	cmd.Stderr = stderr
	ownGroup(cmd)
	untrack, err := procgroup.Start(cmd)
	if err != nil {
		return nil, &Error{Op: "debug models", Cause: err}
	}
	err = cmd.Wait()
	untrack()
	if out.over {
		return nil, &Error{Op: "debug models", Cause: ErrModelsTooLarge}
	}
	if err != nil {
		return nil, &Error{
			Op:       "debug models",
			Text:     cleanStderr(stderr.data),
			TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded),
			Canceled: errors.Is(ctx.Err(), context.Canceled),
			Cause:    err,
		}
	}
	return ParseModels(out.buf.Bytes())
}

func ParseModels(data []byte) ([]string, error) {
	models, err := ParseCatalog(data)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(models))
	for i, m := range models {
		names[i] = m.Slug
	}
	return names, nil
}

// Model is one model Codex's catalog lists for its picker.
type Model struct {
	// Slug is the name its -m flag takes; Display is the name Codex shows
	// people ("" when the catalog gives none Arbor can show).
	Slug, Display string
	// Efforts are the reasoning levels the model takes, in the catalog's
	// order, and DefaultEffort the one it uses when none is given ("" when
	// the catalog names none of Efforts).
	Efforts       []string
	DefaultEffort string
}

// ParseCatalog reads Codex's catalog: the entries it lists in its own picker
// (visibility "list"), in its picker's order (by priority, ties in the
// catalog's order), at most fifty.
func ParseCatalog(data []byte) ([]Model, error) {
	listed, _, err := readCatalog(data)
	return listed, err
}

func ParseUnlisted(data []byte) []Model {
	_, others, _ := readCatalog(data)
	return others
}

func readCatalog(data []byte) (listed, others []Model, err error) {
	var catalog struct {
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, nil, &Error{Op: "debug models", Cause: err}
	}
	type ranked struct {
		Model
		priority int
		hidden   bool
	}
	var found []ranked
	seen := map[string]bool{}
	for _, raw := range catalog.Models {
		var entry struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		}
		if json.Unmarshal(raw, &entry) != nil || !cleanModelName(entry.Slug) || seen[entry.Slug] {
			continue
		}
		seen[entry.Slug] = true
		m, priority := readEntry(raw)
		m.Slug = entry.Slug
		found = append(found, ranked{m, priority, entry.Visibility != "list"})
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return a.priority - b.priority })
	for _, r := range found {
		if r.hidden || len(listed) == maxModelNames {
			others = append(others, r.Model)
			continue
		}
		listed = append(listed, r.Model)
	}
	if len(listed) == 0 {
		return nil, others, &Error{Op: "debug models", Cause: ErrNoModels}
	}
	return listed, others, nil
}

func readEntry(raw json.RawMessage) (Model, int) {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	var m Model
	var display string
	if json.Unmarshal(fields["display_name"], &display) == nil && cleanDisplay(display) {
		m.Display = display
	}
	var levels []json.RawMessage
	_ = json.Unmarshal(fields["supported_reasoning_levels"], &levels)
	for _, level := range levels {
		var l struct {
			Effort string `json:"effort"`
		}
		if json.Unmarshal(level, &l) == nil && cleanEffort(l.Effort) && !slices.Contains(m.Efforts, l.Effort) {
			m.Efforts = append(m.Efforts, l.Effort)
		}
	}
	var def string
	if json.Unmarshal(fields["default_reasoning_level"], &def) == nil && slices.Contains(m.Efforts, def) {
		m.DefaultEffort = def
	}
	var priority int
	if json.Unmarshal(fields["priority"], &priority) != nil {
		priority = 0
	}
	return m, priority
}

func cleanDisplay(s string) bool {
	if strings.TrimSpace(s) != s || s == "" || len([]rune(s)) > maxDisplayLength {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func cleanEffort(s string) bool {
	if s == "" || len(s) > maxEffortLength {
		return false
	}
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

func cleanModelName(s string) bool {
	if s == "" || len(s) > maxModelNameLength || s[0] == '-' || s[0] == '.' || s[0] == '/' {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '-', r == '_', r == '/', r == ':':
		default:
			return false
		}
	}
	return true
}
