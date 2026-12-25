package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const leadWords = "Lead rule ONE."

func eachToldProgram(t *testing.T, run func(t *testing.T, r *branchRig, k programs.Kind)) {
	t.Helper()
	n := 0
	for _, k := range programs.All() {
		n++
		t.Run(k.Name, func(t *testing.T) {
			r := newBranchRig(t, tree.RuntimeClaude)
			r.h.home = t.TempDir()
			run(t, r, k)
		})
	}
	if n != 6 {
		t.Errorf("%d programs, want 6", n)
	}
}

func (r *branchRig) leadPromptAt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(leadWords+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *branchRig) defaultLeadPrompt() string {
	return filepath.Join(r.h.home, ".claude", "lead-prompt.md")
}

func (r *branchRig) lead(t *testing.T, name string) {
	t.Helper()
	if err := r.h.ws.SetProjectLead(r.alpha.ID, name); err != nil {
		t.Fatal(err)
	}
}

func (r *branchRig) handed(t *testing.T, k programs.Kind, name, identity, role string, pos startPos) string {
	t.Helper()
	opts := tmuxdesk.StartOptions{Program: k.Program, Name: name, Dir: r.alpha.Path}
	first := ""
	switch {
	case identity == "":
	case k.FirstPrompt == programs.PromptTyped:
		first = identity
	case k.FirstPrompt == programs.PromptArg:
		opts.Args = []string{identity}
	default:
		opts.PromptFile = promptFileWith(t, identity+"\n")
	}
	msg, ok := r.s.startAgentAt(opts, r.alpha.ID, first, false, role, pos, nil)().(AgentStartedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("message %+v", msg)
	}
	return r.wordsOf(t, r.opts[len(r.opts)-1], msg.FirstMessage)
}

func (r *branchRig) wordsOf(t *testing.T, o tmuxdesk.StartOptions, typed string) string {
	t.Helper()
	switch {
	case typed != "":
		return typed
	case len(o.Args) == 1:
		return o.Args[0]
	case o.PromptFile != "":
		return readText(t, o.PromptFile)
	}
	return ""
}

func (r *branchRig) leadPromptTimes(t *testing.T, k programs.Kind, text string) int {
	t.Helper()
	if !handsLines(k) {
		return strings.Count(text, leadWords)
	}
	if strings.Contains(text, leadWords) {
		t.Errorf("the lead prompt's own text went into the start: %q", text)
	}
	return strings.Count(text, workspace.LeadPromptLine(r.h.ws.LeadPromptCopyPath()))
}

func TestALeadOfEveryProgramGetsItsPositionAndTheLeadPromptOnce(t *testing.T) {
	for _, identity := range []string{"", "You are Px."} {
		eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
			r.leadPromptAt(t, r.defaultLeadPrompt())
			r.lead(t, "plan")
			role := ""
			if identity != "" {
				role = "Px"
			}
			text := r.handed(t, k, "plan", identity, role, startPos{})
			if !strings.HasPrefix(text, identity) || !strings.Contains(text, "You are this project's lead") || !strings.Contains(text, r.h.ws.BriefPath(r.alpha.ID)) {
				t.Errorf("a lead started with %q was handed %q", identity, text)
			}
			if n := r.leadPromptTimes(t, k, text); n != 1 {
				t.Errorf("the lead prompt is there %d times: %q", n, text)
			}
			if handsLines(k) && readText(t, r.h.ws.LeadPromptCopyPath()) != leadWords+"\n" {
				t.Error("Arbor's copy is not the owner's text")
			}
			if strings.Contains(text, "arbor_brief") != k.IsMuse() {
				t.Errorf("names the arbor_brief tool: %q", text)
			}
			if readText(t, r.defaultLeadPrompt()) != leadWords+"\n" {
				t.Error("the owner's file was changed")
			}
		})
	}
}

func TestALeadWhoseIdentityLoadsTheLeadPromptGetsItOnce(t *testing.T) {
	eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		if !handsLines(k) {
			t.Skip("its composed prompt file leaves the second copy out")
		}
		r.leadPromptAt(t, r.defaultLeadPrompt())
		r.lead(t, "plan")
		r.leadIdentity(t)
		text := r.handed(t, k, "plan", leadWords+" Mine too.", "Boss", startPos{})
		if r.leadPromptTimes(t, k, text) != 1 || !strings.HasPrefix(text, "Mine too.") {
			t.Errorf("handed %q", text)
		}
	})
}

func (r *branchRig) leadIdentity(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(r.h.ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.h.ws.RolePath("boss.md"), []byte("---\nname: Boss\nkind: agent\nprompt_file: "+r.defaultLeadPrompt()+"\n---\nMine too.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestASpecialistAWorkerAndAReaderNeverGetTheLeadPrompt(t *testing.T) {
	eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.leadPromptAt(t, r.defaultLeadPrompt())
		r.lead(t, "plan")
		for name, c := range map[string]struct {
			pos  startPos
			want string
		}{
			"spec":   {startPos{specialist: true}, "You are a specialist in"},
			"work":   {startPos{workerOf: "plan"}, r.h.ws.BriefPath(r.alpha.ID)},
			"reader": {startPos{}, "kept by the project lead (plan)"},
		} {
			text := r.handed(t, k, name, "", "", c.pos)
			if !strings.Contains(text, c.want) || r.leadPromptTimes(t, k, text) != 0 || strings.Contains(text, "You are this project's lead") {
				t.Errorf("%s was handed %q", name, text)
			}
		}
		if _, err := os.Stat(r.h.ws.LeadPromptCopyPath()); !os.IsNotExist(err) {
			t.Errorf("a copy was made with no lead started: %v", err)
		}
		if !handsLines(k) {
			return
		}
		r.leadIdentity(t)
		text := r.handed(t, k, "spec2", leadWords+" Mine too.", "Boss", startPos{specialist: true})
		if r.leadPromptTimes(t, k, text) != 0 || !strings.HasPrefix(text, "Mine too.") || !strings.Contains(text, "You are a specialist in") {
			t.Errorf("a specialist started as the lead identity was handed %q", text)
		}
	})
}

func TestAMissingLeadPromptIsSaidOnlyWhenTheOwnerChoseTheFile(t *testing.T) {
	for _, chosen := range []bool{false, true} {
		eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
			if chosen {
				if err := os.WriteFile(filepath.Join(r.h.ws.Home(), "settings.json"), []byte(`{"lead_prompt_file":"`+filepath.Join(r.h.home, "mine.md")+`"}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r.lead(t, "plan")
			text := r.handed(t, k, "plan", "", "", startPos{})
			if !strings.Contains(text, "You are this project's lead") || strings.Contains(text, "it is your lead prompt") {
				t.Errorf("handed %q", text)
			}
			said := strings.Contains(r.s.roles.note, "plan leads without a lead prompt") && strings.Contains(r.s.roles.note, "there is no such file")
			if want := chosen && !k.IsClaudeCode(); said != want {
				t.Errorf("chosen %v: note %q", chosen, r.s.roles.note)
			}
		})
	}
}

func TestAPlainStartWithNothingToSayIsAsBefore(t *testing.T) {
	eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.leadPromptAt(t, r.defaultLeadPrompt())
		for _, rules := range []string{"", "Never push to main.\n"} {
			if rules != "" {
				if k.IsClaudeCode() {
					continue
				}
				if err := os.WriteFile(r.h.ws.RulesPath(), []byte(rules), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if text := r.handed(t, k, "solo", "", "", startPos{}); text != "" {
				t.Errorf("rules %q: handed %q", rules, text)
			}
			if o := r.opts[len(r.opts)-1]; len(o.Args) != 0 || o.PromptFile != "" {
				t.Errorf("rules %q: options %+v", rules, o)
			}
		}
		if r.s.roles.note != "" {
			t.Errorf("note %q", r.s.roles.note)
		}
	})
}

func TestAPlainStartKnowsItsTeamWithNoLead(t *testing.T) {
	eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.h.team = true
		r.s.syncTeamSetting()
		if text := r.handed(t, k, "solo", "", "", startPos{}); !strings.Contains(text, r.h.ws.TeamPath(r.alpha.ID)) {
			t.Errorf("handed %q", text)
		}
	})
}

func (r *branchRig) comesBack(t *testing.T, k programs.Kind, fresh bool) {
	t.Helper()
	id := againConversation
	if fresh {
		id = ""
	}
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: k.Runtime, ID: id, Dir: r.alpha.Path, Name: "again", ProjectID: r.alpha.ID, NoConversation: fresh}); err != nil {
		t.Fatal(err)
	}
}

func (r *branchRig) toldNow(t *testing.T, clear bool) []workspace.MailMessage {
	t.Helper()
	_, mail, problem := r.h.ws.LoadHeldMail()
	if problem != "" {
		t.Fatal(problem)
	}
	if clear {
		if _, err := r.h.ws.ChangeHeldMail(func(_ map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) { *mail = nil }); err != nil {
			t.Fatal(err)
		}
		for _, e := range mail {
			r.h.ws.ToldArrived(e.Project, e.To)
		}
	}
	return mail
}

func eachToldAgain(t *testing.T, run func(t *testing.T, r *branchRig, k programs.Kind)) {
	t.Helper()
	agents := append(againAgents(), againAgent{id: programs.IDCodex, onPath: func(*testing.T) {}})
	for _, a := range agents {
		k := programs.ByID(a.id)
		t.Run(k.Name, func(t *testing.T) {
			r, _ := resumeRig(t)
			a.onPath(t)
			if a.keeps == nil {
				codexThreadForRig(t, r, againConversation)
			} else {
				a.keeps(t, r.h.home, r.alpha.Path)
			}
			r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return nil })
			run(t, r, k)
		})
	}
	for _, k := range programs.All() {
		if handsLines(k) != (k.IsCodex() || k.IsGrok() || k.IsAntigravity() || k.IsMuse()) {
			t.Errorf("%s is in no case of this test", k.Name)
		}
	}
}

func TestAResumedAgentIsToldItsPositionOnceAndAgainOnlyWhenItChanges(t *testing.T) {
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.leadPromptAt(t, r.defaultLeadPrompt())
		r.lead(t, "again")
		r.comesBack(t, k, false)
		mail := r.toldNow(t, true)
		if len(mail) != 1 || mail[0].To != "again" || mail[0].From != workspace.MailFromArbor || mail[0].Pane != "%5" || mail[0].PanePID != 55 {
			t.Fatalf("mail %+v", mail)
		}
		if text := mail[0].Text; !strings.HasPrefix(text, workspace.LeadPromptLine(r.h.ws.LeadPromptCopyPath())) || !strings.Contains(text, "you are this project's lead") {
			t.Errorf("text %q", text)
		}
		if why := MailProblem(mail[0].From, mail[0].Text, k.Program); why != "" {
			t.Errorf("can't be typed: it %s", why)
		}
		file := readText(t, r.h.ws.BriefPromptPath(r.alpha.ID, "again"))
		if !strings.Contains(file, "You are this project's lead") || strings.Contains(file, "arbor_brief") != k.IsMuse() {
			t.Errorf("the file it is to read says %q", file)
		}
		for range 2 {
			r.comesBack(t, k, false)
			if mail := r.toldNow(t, true); len(mail) != 0 {
				t.Errorf("told again: %+v", mail)
			}
		}
		r.lead(t, "other")
		if err := r.h.ws.AddSpecialist(r.alpha.ID, "again"); err != nil {
			t.Fatal(err)
		}
		r.comesBack(t, k, false)
		mail = r.toldNow(t, true)
		if len(mail) != 1 || !strings.Contains(mail[0].Text, "you are a specialist in this project") || strings.Contains(mail[0].Text, "lead prompt") {
			t.Errorf("after the change: %+v", mail)
		}
		r.comesBack(t, k, false)
		if mail := r.toldNow(t, true); len(mail) != 0 {
			t.Errorf("told the change twice: %+v", mail)
		}
	})
}

func TestAnAgentStoppedBeforeItReadItsPositionIsToldAtItsNextStart(t *testing.T) {
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.lead(t, "again")
		r.comesBack(t, k, false)
		first := r.toldNow(t, false)
		r.comesBack(t, k, false)
		if mail := r.toldNow(t, false); len(first) != 1 || len(mail) != 1 || mail[0].ID == first[0].ID {
			t.Errorf("first %+v, then %+v", first, mail)
		}
	})
}

func TestAnAgentToldAtItsStartIsNotToldWhenItComesBack(t *testing.T) {
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.leadPromptAt(t, r.defaultLeadPrompt())
		r.lead(t, "again")
		if err := r.h.ws.KeepToldPlace(r.alpha.ID, "again", workspace.PlaceSpecialist, false); err != nil {
			t.Fatal(err)
		}
		r.comesBack(t, k, true)
		if mail := r.toldNow(t, true); len(mail) != 0 {
			t.Errorf("a new start was sent %+v", mail)
		}
		r.comesBack(t, k, false)
		if mail := r.toldNow(t, true); len(mail) != 0 {
			t.Errorf("told twice: %+v", mail)
		}
	})
}

func TestAResumeWithNothingToSayTellsNothing(t *testing.T) {
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.leadPromptAt(t, r.defaultLeadPrompt())
		r.comesBack(t, k, false)
		if mail := r.toldNow(t, true); len(mail) != 0 || r.s.roles.note != "" {
			t.Errorf("mail %+v, note %q", mail, r.s.roles.note)
		}
	})
}

func TestAPlainOpenCodeAgentGetsItsLinesAtEveryStartAndNoneOfThemCanRefuseIt(t *testing.T) {
	r, _ := resumeRig(t)
	openCodeOnPath(t, true)
	r.leadPromptAt(t, r.defaultLeadPrompt())
	r.lead(t, "oc")
	var got tmuxdesk.StartOptions
	lines := ""
	r.s.SetRestoreStart(func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got, lines = o, tmuxdesk.LinesOnly(ctx)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	r.s.SetBranchOps(r.g, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		got, lines = o, tmuxdesk.LinesOnly(ctx)
		return tmuxdesk.Started{Name: o.Name, Pane: "%7", PID: 4242}, nil
	})
	const id = "ses_000000000001abcdefghijklmn"
	ctx := context.Background()
	opts := tmuxdesk.StartOptions{Program: "opencode", Name: "oc", Dir: r.alpha.Path}
	ways := map[string]func() error{
		"c": func() error {
			return r.s.startAgentAs(opts, r.alpha.ID, "", false, "", false)().(AgentStartedMsg).Err
		},
		"R": func() error {
			_, err := r.s.RestoreAgent(ctx, RestoreSpec{Runtime: "opencode", ID: id, Dir: r.alpha.Path, Name: "oc", ProjectID: r.alpha.ID})
			return err
		},
		":restart": func() error {
			_, err := r.s.ResumeAgent(ctx, "opencode", id, r.alpha.Path, "oc", false)
			return err
		},
		":close": func() error {
			_, err := r.s.StartOpenCodeFresh(ctx, r.alpha.Path, "oc", id)
			return err
		},
	}
	for way, start := range ways {
		for range 2 {
			got, lines = tmuxdesk.StartOptions{}, ""
			if err := start(); err != nil {
				t.Fatalf("%s: %v", way, err)
			}
			if text := r.wordsOf(t, got, ""); !strings.Contains(text, "You are this project's lead") || strings.Count(text, leadWords) != 1 {
				t.Errorf("%s: handed %q", way, text)
			}
			if lines == "" || lines != got.PromptFile {
				t.Errorf("%s: the start is not told that %q holds only project lines (%q)", way, got.PromptFile, lines)
			}
		}
	}
	if mail := r.toldNow(t, true); len(mail) != 0 {
		t.Errorf("mail %+v", mail)
	}
}

func TestAPlainStartCutShortSaysItsProjectLinesNotAnIdentity(t *testing.T) {
	notice := StartedNotice(AgentStartedMsg{Name: "gx", LinesCut: cutLines, plain: true})
	if strings.Contains(notice, "identity") || !strings.Contains(notice, "the end of its project lines did not fit") {
		t.Errorf("notice %q", notice)
	}
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.HandlePromptSent(PromptSentMsg{Name: "cx", Lines: true})
	if strings.Contains(r.h.notice, "identity") || !strings.Contains(r.h.notice, "its project lines") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestAWorkerStartedAsTheLeadIdentityNeverGetsTheLeadPrompt(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			r, _ := workerRig(t)
			r.h.home = t.TempDir()
			r.leadPromptAt(t, r.defaultLeadPrompt())
			r.leadIdentity(t)
			r.h.resolved = tmuxdesk.StartOptions{Program: k.Program, PromptFile: promptFileWith(t, leadWords+"\n\nMine too.\n")}
			cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Craft: "Boss", Program: k.ID, Task: "fix it"})
			if cmd == nil {
				t.Fatalf("no start: %s", why)
			}
			msg, ok := cmd().(AgentStartedMsg)
			if !ok || msg.Err != nil {
				t.Fatalf("message %+v", msg)
			}
			text := r.wordsOf(t, r.opts[len(r.opts)-1], msg.FirstMessage)
			if strings.Contains(text, leadWords) || strings.Contains(text, "it is your lead prompt") || !strings.Contains(text, "Mine too.") {
				t.Errorf("handed %q", text)
			}
		})
	}
}
