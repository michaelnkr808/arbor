// Package usagehook is how a Claude agent that Arbor started tells Arbor how
// full the owner's usage windows are.
//
// The idea in plain words: Claude Code runs a "status line" command on every
// refresh and hands it, as JSON on stdin, the percentage of the 5-hour and
// weekly windows used. Arbor starts its Claude agents with a status line
// command that is Arbor itself (`arbor statusline`); that command saves the
// figures where Home reads them (claude_usage.json in Arbor's home) and
// prints one short line for the agent's own screen.
package usagehook

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The names Claude Code and Arbor use for the two windows (the same keys
// internal/app/usage.go keeps).
const (
	keyFiveHour = "five_hour"
	keyWeek     = "seven_day"
)

// statusInput is the part of Claude Code's status line JSON this uses.
type statusInput struct {
	// SessionID is Claude Code's conversation id: the context figure is
	// saved under it (workspace.SaveContextFigure).
	SessionID string `json:"session_id"`
	Model     struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	ContextWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
	} `json:"context_window"`
	RateLimits map[string]struct {
		UsedPercentage *float64 `json:"used_percentage"`
		ResetsAt       *float64 `json:"resets_at"`
	} `json:"rate_limits"`
}

// RunCommand is `arbor statusline [--config-dir <dir>]`. It never fails
// loudly: on bad input it prints a short line and returns 0.
func RunCommand(args []string, in io.Reader, out io.Writer, now time.Time) int {
	configDir := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--config-dir" && i+1 < len(args) {
			configDir = args[i+1]
			i++
		} else if v, ok := strings.CutPrefix(args[i], "--config-dir="); ok {
			configDir = v
		}
	}
	raw, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		fmt.Fprintln(out, "arbor: no status")
		return 0
	}
	var s statusInput
	if err := json.Unmarshal(raw, &s); err != nil {
		fmt.Fprintln(out, "arbor: no status")
		return 0
	}
	home := configDir
	if home == "" {
		if home, err = workspace.DefaultHome(); err != nil {
			home = ""
		}
	}
	// The line first: nothing a save does (or fails to do) can hold it up
	// or change it.
	fmt.Fprintln(out, line(s))
	fresh := figures(s, now)
	if home != "" && len(fresh) > 0 {
		_ = save(home, fresh) // a failed save only costs the figure
	}
	if home != "" {
		saveContext(home, s, now) // its own small file: no lock, and a quick no when saved under 30 seconds ago
	}
	return 0
}

// figures turns the rate limits into saved windows, stamped with now.
func figures(s statusInput, now time.Time) map[string]workspace.UsageFigure {
	out := map[string]workspace.UsageFigure{}
	for key, label := range map[string]string{keyFiveHour: "5 hours", keyWeek: "week"} {
		w, ok := s.RateLimits[key]
		if !ok || w.UsedPercentage == nil || *w.UsedPercentage < 0 || math.IsNaN(*w.UsedPercentage) {
			continue
		}
		f := workspace.UsageFigure{Label: label, Used: math.Min(*w.UsedPercentage/100, 1), SeenAt: now}
		if w.ResetsAt != nil && *w.ResetsAt > 0 {
			f.ResetsAt = time.Unix(int64(*w.ResetsAt), 0)
		}
		out[key] = f
	}
	return out
}

// save merges the figures into the file: a window is replaced only by a
// newer figure, and a window not reported now keeps its saved one. The read,
// the compare and the write happen under the file lock every writer of the
// file takes (workspace.MergeClaudeUsage), so two agents saving at the same
// moment, or an agent and Arbor, never leave the older figure behind. A save
// that finds the lock busy is skipped (workspace.ErrUsageBusy).
func save(home string, fresh map[string]workspace.UsageFigure) error {
	_, err := workspace.Open(home).MergeClaudeUsage(fresh)
	return err
}

// saveContext saves how full the conversation's context is, under its
// session id, for the inbox's "context is nearly full" flag. The workspace
// writes it at most every 30 seconds per session. A figure that is missing, or
// a save that fails, is skipped without a word.
func saveContext(home string, s statusInput, now time.Time) {
	if s.SessionID != "" && s.Model.ID != "" {
		_, _ = workspace.Open(home).SaveContextModel(s.SessionID, s.Model.ID, now)
	}
	p := s.ContextWindow.UsedPercentage
	if s.SessionID == "" || p == nil || *p < 0 || math.IsNaN(*p) {
		return
	}
	_, _ = workspace.Open(home).SaveContextFigure(s.SessionID, *p/100, now)
}

// line is the short text the agent shows: model · context · 5h N% · week N%.
func line(s statusInput) string {
	var parts []string
	if s.Model.DisplayName != "" {
		parts = append(parts, s.Model.DisplayName)
	}
	if p := s.ContextWindow.UsedPercentage; p != nil {
		parts = append(parts, fmt.Sprintf("ctx %d%%", int(*p+0.5)))
	}
	if w, ok := s.RateLimits[keyFiveHour]; ok && w.UsedPercentage != nil {
		parts = append(parts, fmt.Sprintf("5h %d%%", int(*w.UsedPercentage+0.5)))
	}
	if w, ok := s.RateLimits[keyWeek]; ok && w.UsedPercentage != nil {
		parts = append(parts, fmt.Sprintf("week %d%%", int(*w.UsedPercentage+0.5)))
	}
	if len(parts) == 0 {
		return "arbor"
	}
	return strings.Join(parts, " · ")
}

// ShellQuote quotes one word for a shell (single quotes).
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Settings returns the JSON for claude's --settings flag that installs the
// status line command, or "" when the owner already has a status line of
// their own (in $CLAUDE_CONFIG_DIR/settings.json when that is set,
// ~/.claude/settings.json, or the project's .claude/settings.json or
// settings.local.json) so theirs is not replaced. It only reads; a file it
// cannot parse counts as "has one", to be safe.
func Settings(exe, configDir, userHome, projectDir string) string {
	if exe == "" || HasOwnStatusLine(userHome, projectDir) {
		return ""
	}
	cmd := ShellQuote(exe) + " statusline"
	if configDir != "" {
		cmd += " --config-dir " + ShellQuote(configDir)
	}
	b, _ := json.Marshal(map[string]any{"statusLine": map[string]any{"type": "command", "command": cmd}})
	return string(b)
}

// HasOwnStatusLine reports whether one of the owner's Claude settings files
// sets statusLine (or cannot be read as JSON). When CLAUDE_CONFIG_DIR is set,
// Claude Code reads the user settings from there, so that settings.json is
// looked at too.
func HasOwnStatusLine(userHome, projectDir string) bool {
	var files []string
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		files = append(files, filepath.Join(dir, "settings.json"))
	}
	if userHome != "" {
		files = append(files, filepath.Join(userHome, ".claude", "settings.json"))
	}
	if projectDir != "" {
		files = append(files, filepath.Join(projectDir, ".claude", "settings.json"),
			filepath.Join(projectDir, ".claude", "settings.local.json"))
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return true
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(data, &m) != nil {
			return true
		}
		if _, ok := m["statusLine"]; ok {
			return true
		}
	}
	return false
}
