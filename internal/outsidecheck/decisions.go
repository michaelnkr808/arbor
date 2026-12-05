package outsidecheck

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The decisions-log read.
//
// The idea in plain words: an autopilot lead decides things alone and writes
// each decision in a log. Once a day, for each project that has a lead and
// such a log, Codex (a different mind from the lead's) reads the newest log
// and lists only the decisions it thinks are wrong or risky. If it names any,
// the inbox shows a flag with its answer; if it says NONE, nothing shows. The
// log is the only text Arbor itself sends. Codex runs in its read-only sandbox
// with its shell tool turned off, with no saved session, in an empty scratch
// folder inside the Arbor home. That limits it but does not make it blind: a
// read-only Codex can still read files on this computer through its own other
// tools, and a log whose text asks it to could be followed.
// Nothing here stops that; the log is written by an agent the owner already
// trusts with the same files.

// MaxLog is how much of a decisions log is sent.
const MaxLog = 64 << 10

// Prompt is what Codex is asked, before the log.
const Prompt = "These are decisions an AI lead made on its own. List only the ones you think are wrong or risky, each with one line why. Say NONE if there are none."

// LeadLog is a project that has a lead and may have a decisions log.
type LeadLog struct {
	ProjectID string
	Project   string
	Lead      string
	// Dirs are the folders a decisions log may be in (their
	// .arbor-autopilot/ folder): the lead's own folder and the project's.
	Dirs []string
}

var decisionsFile = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-decisions\.md$`)

// newestLog finds the newest *-decisions.md in the folders' autopilot log
// folders: a plain file (never a link), not empty. "" when there is none.
func newestLog(dirs []string) string {
	type cand struct {
		path string
		mod  int64
	}
	var all []cand
	seen := map[string]bool{}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		d = filepath.Join(d, autopilot.LogDir)
		if seen[d] {
			continue
		}
		seen[d] = true
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, en := range entries {
			if !decisionsFile.MatchString(en.Name()) {
				continue
			}
			info, err := os.Lstat(filepath.Join(d, en.Name()))
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				continue
			}
			all = append(all, cand{filepath.Join(d, en.Name()), info.ModTime().UnixNano()})
		}
	}
	if len(all) == 0 {
		return ""
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod > all[j].mod })
	return all[0].path
}

// ReadDecisions does the day's read for one lead's project, when it is due:
// the setting is on, the project was not read today, a log exists and reads
// back with text, Codex is installed and not near its plan's limit, and a
// check is left. The check is spent only after the log was found and read. It
// returns the daily-log lines. A project with no log, or already read, costs
// no check.
func (e *Env) ReadDecisions(ctx context.Context, l LeadLog) []string {
	cfg := e.cfg()
	if !cfg.Read || cfg.Limit <= 0 || cfg.Checker == keys.CheckerOff {
		return nil
	}
	now := e.now()
	if e.WS.DecisionsReadToday(l.ProjectID, now) {
		return nil
	}
	logPath := newestLog(l.Dirs)
	if logPath == "" {
		return nil
	}
	text, _, err := readPlain(logPath, MaxLog)
	if err != nil || strings.TrimSpace(text) == "" {
		return nil // gone, a link, or empty by now: nothing to read and nothing spent
	}
	name := common.Quoted(l.Lead)
	custom := cfg.Checker == keys.CheckerCustom
	who := "Codex"
	if custom {
		who = CommandName(cfg.Command)
	}
	skipped := func(why string) []string { return []string{who + " read of " + name + "'s decisions skipped: " + why} }
	var c Codex
	if custom {
		if why := e.customProblem(cfg); why != "" {
			return skipped(why)
		}
		if e.WS.OutsideUsed(now) >= cfg.Limit {
			return skipped(WhyCustomCap)
		}
	} else {
		c = e.codex()
		if !c.Available() {
			return skipped(WhyMissing)
		}
		if used := e.WS.OutsideUsed(now); used >= cfg.Limit {
			return skipped(WhyCap)
		}
		if lim, err := c.Limits(ctx); err == nil && lim.Near(NearLimit) {
			return skipped(WhyNear)
		}
	}
	take, err := e.WS.TakeDecisionsRead(l.ProjectID, now, cfg.Limit)
	switch {
	case err != nil:
		return skipped("the daily count could not be written")
	case take == workspace.ReadAlready:
		return nil
	case take == workspace.ReadCapped:
		if custom {
			return skipped(WhyCustomCap)
		}
		return skipped(WhyCap)
	}
	scratch, err := e.scratch()
	if err != nil {
		return []string{who + " read of " + name + "'s decisions failed: " + oneLine(err.Error())}
	}
	defer os.RemoveAll(scratch)
	var res codexcli.Result
	if custom {
		res.Text, err = e.custom(ctx, scratch, Prompt+"\n\n"+text)
	} else {
		res, err = c.Exec(ctx, codexExec(scratch, Prompt+"\n\n"+text))
	}
	if err != nil {
		return []string{who + " read of " + name + "'s decisions failed: " + common.CleanLine(err.Error(), 120)}
	}
	answer := strings.TrimSpace(res.Text)
	read := workspace.CodexRead{At: now, Lead: l.Lead, Log: filepath.Base(logPath)}
	if !IsNone(answer) {
		read.Count, read.Answer = CountQuestions(answer), answer
	}
	if err := e.WS.SaveCodexRead(l.ProjectID, read); err != nil {
		return []string{who + " read of " + name + "'s decisions: the answer could not be saved"}
	}
	if read.Count == 0 {
		return []string{who + " read " + name + "'s decisions: nothing it disagrees with"}
	}
	return []string{who + " read " + name + "'s decisions: " + common.Plural(read.Count, "question") + " (the inbox has the answer)"}
}

// codexExec is one read-only Codex turn in an empty scratch folder: no
// shell tool, no saved session.
func codexExec(dir, prompt string) codexcli.ExecOptions {
	return codexcli.ExecOptions{Dir: dir, Prompt: prompt, Sandbox: "read-only", Ephemeral: true, SkipGitCheck: true, DisableShell: true}
}

// IsNone reports whether the answer is just "NONE" (case and punctuation
// around it do not matter).
func IsNone(answer string) bool {
	s := strings.TrimFunc(answer, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("*_`.!\"'#:-", r) })
	return strings.EqualFold(s, "NONE")
}

var listItem = regexp.MustCompile(`^\s*(?:[-*\x{2022}]|\d+[.)])\s+\S`)

// CountQuestions is how many decisions the answer names: its list items, or 1
// when it is not a list.
func CountQuestions(answer string) int {
	n := 0
	for _, line := range strings.Split(answer, "\n") {
		if listItem.MatchString(line) {
			n++
		}
	}
	return max(n, 1)
}
