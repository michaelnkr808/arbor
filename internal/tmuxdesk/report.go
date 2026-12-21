package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// ReportWord is the arbor subcommand an agent's program runs after each turn
// to tell Arbor which conversation it is in (cmd/arbor codexturn.go).
const ReportWord = "codex-turn"

// Report is what a start gave an agent of a program that reports its
// conversation (programs.ConversationReported): the name of its report and
// the secret made for that start (workspace.NewTurnReport), or Own when the
// person has that setting of their own, so Arbor passed none, or Missing
// when the report could not be set up, so the agent reports nothing. The
// zero Report is a start of another program.
type Report struct {
	Name, Key string
	Own       bool
	Missing   bool
	// Unread is Own for a config file Arbor could not read for certain
	// (codexcli.SettingUnread), not one that has the setting.
	Unread bool
}

// ReportCommand is the command an agent's program runs after each turn for
// the report r of a start: Arbor's own program exe with its home.
func ReportCommand(exe, home string, r Report) []string {
	return []string{exe, ReportWord, "--config-dir", home, "--agent", r.Name, "--key", r.Key}
}

// reportSetting is what the person's config says of key for a start of
// Codex in dir (codexcli.SettingOf).
var reportSetting = func(key, dir string) codexcli.Setting {
	home, _ := os.UserHomeDir()
	return codexcli.SettingOf(codexcli.Home(home), dir, key)
}

// reportCodexHome is the Codex folder the report's choice reads
// (codexcli.Home), the one the start then gives the agent.
var reportCodexHome = func() string {
	home, _ := os.UserHomeDir()
	return codexcli.Home(home)
}

// ownReportWords is the person's own value of key that a start of Codex in
// dir would use, when Arbor can tell it for certain (codexcli.OwnNotify).
var ownReportWords = func(key, dir string) ([]string, bool) {
	home, _ := os.UserHomeDir()
	return codexcli.OwnNotify(codexcli.Home(home), dir, key)
}

// notifyWayOf is how the program binary runs a Computer Use helper's
// notify (codexcli.NotifyWayOf).
var notifyWayOf = codexcli.NotifyWayOf

// ownLine is how a start carries the person's own notify command theirs
// along with Arbor's report: after its report command and a "--" (Wrap: the
// report command runs theirs, cmd/arbor codexturn.go: wrap), or, for a
// Computer Use helper's line run by a Codex with codexcli.NotifyChain, with
// the report command as the line's previous notifier, which that Codex runs
// itself (chain). When Arbor can't carry it exactly as Codex would
// run it: then both are false and the start gives no report.
func ownLine(theirs []string, program string) (wrap, chain bool) {
	if !codexcli.HelperLine(theirs) {
		return true, false
	}
	switch notifyWayOf(program) {
	case codexcli.NotifyPlain:
		return true, false
	case codexcli.NotifyChain:
		return false, len(theirs) == 2
	case codexcli.NotifyUnknown:
	}
	return false, false
}

// reportLine is the notify command a start gives for report r: the report
// command, after it the person's own words theirs when wrap, or the
// person's Computer Use helper line with the report command as its previous
// notifier when chain. nil when it can't be made.
func reportLine(exe, home string, r Report, theirs []string, wrap, chain bool) []string {
	command := ReportCommand(exe, home, r)
	switch {
	case wrap:
		return slices.Concat(command, []string{WrapWord}, theirs)
	case chain:
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if e.Encode(command) != nil {
			return nil
		}
		return []string{theirs[0], theirs[1], codexcli.PreviousNotify, strings.TrimSuffix(b.String(), "\n")}
	}
	return command
}

// WrapWord comes between Arbor's report command and the person's own notify
// command it runs after its report.
const WrapWord = "--"

// given is the report a start gives the agent, its words for the program's
// command line, and env, the word that gives the program the settings
// folder Arbor read (its row's ConfigDirEnv), so the agent reads the very
// files Arbor's choice of words came from.
type given struct {
	report Report
	words  []string
	env    string
}

type givenKey struct{}

// givenOf is the report giveReport put on ctx; the zero given for none.
func givenOf(ctx context.Context) given {
	g, _ := ctx.Value(givenKey{}).(given)
	return g
}

// giveReport makes the report of a start of o (Report) and puts it on ctx,
// for a program whose row reports its conversation: Own when the person has
// that setting of their own; Missing when Arbor does not know its own
// program and home, or the report's file (written before the start,
// workspace.OpenTurnReport) can't be made, or the Codex folder Arbor read is
// not a folder that is there (Codex refuses a CODEX_HOME that is not, and
// without it the agent may read another one); else the report, its words,
// and that folder for the agent's start.
func (d *Desk) giveReport(ctx context.Context, o StartOptions, program string) context.Context {
	k := startKind(o.Program)
	l := k.Launch()
	if !k.Learns(programs.ConversationReported) || l.ReportKey == "" {
		return ctx
	}
	give := func(g given) context.Context {
		TellReport(ctx, g.report)
		return context.WithValue(ctx, givenKey{}, g)
	}
	var theirs []string
	wrap, chain := false, false
	switch s := reportSetting(l.ReportKey, o.Dir); s {
	case codexcli.SettingNone:
	case codexcli.SettingOwn:
		words, ok := ownReportWords(l.ReportKey, o.Dir)
		if ok {
			wrap, chain = ownLine(words, program)
		}
		if !wrap && !chain {
			return give(given{report: Report{Own: true}})
		}
		theirs = words
	case codexcli.SettingUnread:
		return give(given{report: Report{Own: true, Unread: true}})
	}
	missing := given{report: Report{Missing: true}}
	if d.ReportExe == "" || d.ReportHome == "" {
		return give(missing)
	}
	folder := reportCodexHome()
	if info, err := os.Stat(folder); l.ConfigDirEnv == "" || !filepath.IsAbs(folder) || err != nil || !info.IsDir() {
		return give(missing)
	}
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		return give(missing)
	}
	r := Report{Name: name, Key: key}
	line := reportLine(d.ReportExe, d.ReportHome, r, theirs, wrap, chain)
	words := l.ReportWords(line)
	if len(line) == 0 || len(words) == 0 || workspace.Open(d.ReportHome).OpenTurnReport(name, key) != nil {
		return give(missing)
	}
	return give(given{report: r, words: words, env: l.ConfigDirEnv + "=" + tmuxSafe(folder)})
}

// StartReport is the report a start of o with the program binary gives the
// agent, made as that start makes it (giveReport: its file is written in
// the Desk's home), and the words and the settings folder word it passes:
// what a check outside a start asks of the choice.
func (d *Desk) StartReport(o StartOptions, program string) (r Report, words []string, env string) {
	g := givenOf(d.giveReport(context.Background(), o, program))
	return g.report, g.words, g.env
}

// startArgsWith is startArgs with the report words of the start g put right
// after the program and its fixed words, before any subcommand (Codex takes
// its -c settings there for every subcommand), and its settings folder word
// right before the program, after every other variable env sets.
func startArgsWith(name, programPath string, o StartOptions, g given) []string {
	args := startArgs(name, programPath, o)
	report := g.words
	if len(report) == 0 {
		return args
	}
	sep := slices.Index(args, "--")
	at := slices.Index(args[sep+1:], programPath)
	if sep < 0 || at < 0 {
		return args
	}
	prog := sep + 1 + at
	after := prog + 1 + len(startKind(o.Program).Launch().Fixed)
	var env []string
	if g.env != "" {
		env = []string{g.env}
	}
	return slices.Concat(args[:prog], env, args[prog:after], report, args[after:])
}

// dropReport settles the reports of a start (on ctx) that answered err.
// One that ran removes the file of the report its last start gave
// (WithOldReport): its stopped process never writes it again. One that
// provably started nothing (StartedNothing) removes the file of the report
// it was given, keeps the last one, and tells the report sink
// (WithReportSink) it gave none. Any other may have run and keeps both, for
// its answer to choose.
func (d *Desk) dropReport(ctx context.Context, err error) {
	g, gave := ctx.Value(givenKey{}).(given)
	if !gave {
		return
	}
	switch {
	case err == nil:
		if old, _ := ctx.Value(oldReportKey{}).(string); old != "" && d.ReportHome != "" {
			workspace.Open(d.ReportHome).DropTurnReport(old)
		}
	case StartedNothing(err):
		if g.report.Name != "" {
			workspace.Open(d.ReportHome).DropTurnReport(g.report.Name)
		}
		TellReport(ctx, Report{})
	}
}

type reportedKey struct{}

type oldReportKey struct{}

type reportSinkKey struct{}

// WithReportSink has the start on ctx put in to the report it gives the
// agent (giveReport): the zero Report when its program reports nothing, so
// the start's answer can write the new report's name in the record at once.
func WithReportSink(ctx context.Context, to *Report) context.Context {
	return context.WithValue(ctx, reportSinkKey{}, to)
}

// TellReport puts r in the report sink on ctx (WithReportSink), if there is
// one: what a start that gave its agent report r says.
func TellReport(ctx context.Context, r Report) {
	if to, _ := ctx.Value(reportSinkKey{}).(*Report); to != nil {
		*to = r
	}
}

// WithOldReport marks a start again with the name of the report the agent's
// last start gave it: a start that ran removes that report's file, whatever
// report it gives (dropReport), so no record can go on reading a report its
// stopped process will never write again; one that provably did not run
// leaves it, so the record still reads it.
func WithOldReport(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, oldReportKey{}, name)
}

// WithReported marks a start again (w, :restart, R) as one that continues
// conversation id because the agent's own process reported it
// (programs.ConversationReported): the conversation's file must be in the
// agent's folder, and other conversations there don't matter.
func WithReported(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, reportedKey{}, id)
}

// Reported is the conversation WithReported marked ctx with, "" for none.
func Reported(ctx context.Context) string {
	id, _ := ctx.Value(reportedKey{}).(string)
	return id
}

func reportKey(pane string, pid int) string { return pane + "\t" + strconv.Itoa(pid) }

// rememberReport keeps the report a start gave the agent in pane, process
// pid, for ReportOf.
func (d *Desk) rememberReport(pane string, pid int, r Report) {
	if r == (Report{}) || pane == "" || pid <= 1 {
		return
	}
	d.reportsMu.Lock()
	defer d.reportsMu.Unlock()
	if d.reports == nil {
		d.reports = map[string]Report{}
	}
	d.reports[reportKey(pane, pid)] = r
}

// ReportOf is the report this Desk's start gave the agent in pane, process
// pid; ok is false when it started none there.
func (d *Desk) ReportOf(pane string, pid int) (Report, bool) {
	d.reportsMu.Lock()
	defer d.reportsMu.Unlock()
	r, ok := d.reports[reportKey(pane, pid)]
	return r, ok
}
