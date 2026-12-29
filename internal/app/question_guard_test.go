package app

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

var askedThroughAnother = map[string]string{
	"projectStore":    "the open project's records",
	"projectHold":     "results that wait for a project's lock",
	"trackState":      "what changed since the last frame",
	"motionState":     "vim counts and g prefixes",
	"replyWaitState":  "a reply box that is not open yet",
	"replyHeldState":  "keys after an r that did nothing",
	"burstGroupState": "the read being held",
	"lineHeldState":   "a key held for the : line",
	"pasteEscState":   "an Esc inside a paste",
	"askWaitState":    "keys while a request is read",
	"answerGateState": "the gate every answer passes through, not a question",
	"sweepState":      "its question is the ovSweep overlay, which oneState answers for",
	"setupMovesState": "a background pass that moves setup files; it asks nothing",
	"autopilotState":  "its question is the ovAutopilot overlay, which oneState answers for",
	"closeBatch":      "its question is the ovCloseAll overlay, which oneState answers for",
	"pauseBatch":      "its question is the ovPauseAll overlay, which oneState answers for",
	"closeKeeper":     "the claim on a closing agent",
	"leadKeepState":   "a lead kept across a restart",
	"outsideState":    "agents Arbor did not start",
	"homePanelState":  "the Home overlay, which asks nothing",
	"waitingState":    "results that wait for a frame",
	"themeState":      "the colours",
	"requestPanel":    "its question is the ovRequest overlay, which oneState answers for",
	"activityState":   "the inbox's activity line",
	"pipelineState":   "the pipeline overlay, which asks nothing",
	"searchState":     "the search overlay, which asks nothing",
	"ownCmdState":     "its question is asked on the : line, which lineEdit answers for",
}

func modelFields(rt reflect.Type) []reflect.StructField {
	var out []reflect.StructField
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		base := f.Type
		for base.Kind() == reflect.Pointer {
			base = base.Elem()
		}
		if f.Anonymous && base.Kind() == reflect.Struct && strings.HasSuffix(base.Name(), "Fields") {
			out = append(out, modelFields(base)...)
			continue
		}
		if base.Name() != "" && strings.HasPrefix(base.PkgPath(), "github.com/michaelnkr808/arbor/") {
			out = append(out, f)
		}
	}
	return out
}

func takesKeys(rt reflect.Type) bool {
	pt := rt
	if pt.Kind() != reflect.Pointer {
		pt = reflect.PointerTo(rt)
	}
	for i := 0; i < pt.NumMethod(); i++ {
		if n := pt.Method(i).Name; n == "Update" || n == "HandleKey" {
			return true
		}
	}
	return false
}

func TestEveryViewSaysWhetherItIsAsking(t *testing.T) {
	m := &Model{view: common.ViewSettings, settingsFields: settingsFields{keys: &keySetup{State: &settingsview.State{}}}}
	asked := map[reflect.Type]bool{}
	for _, a := range m.questionAskers() {
		rt := reflect.TypeOf(a)
		asked[rt] = true
		if rt.Kind() == reflect.Pointer {
			asked[rt.Elem()] = true
		}
	}
	asker := reflect.TypeOf((*questionAsker)(nil)).Elem()
	for _, f := range modelFields(reflect.TypeOf(Model{})) {
		base := f.Type
		for base.Kind() == reflect.Pointer {
			base = base.Elem()
		}
		if asked[f.Type] || asked[base] {
			continue
		}
		if base == reflect.TypeOf(inboxview.State{}) {
			continue
		}
		if takesKeys(base) {
			t.Errorf("Model.%s (%s) takes keys but is not asked whether a question is open: give it QuestionOpen() and add it to questionAskers", f.Name, f.Type)
			continue
		}
		if base.PkgPath() != reflect.TypeOf(Model{}).PkgPath() {
			continue
		}
		if reflect.PointerTo(base).Implements(asker) {
			t.Errorf("Model.%s (%s) can say whether it is asking but questionAskers leaves it out", f.Name, f.Type)
			continue
		}
		if _, ok := askedThroughAnother[base.Name()]; !ok {
			t.Errorf("Model.%s (%s) is new: give it QuestionOpen() and add it to questionAskers, or name it in askedThroughAnother with why it asks nothing of its own", f.Name, f.Type)
		}
	}
}

var answerHandlers = map[string]string{
	"questionLineKey":          "answers nothing: Enter there runs the : line that covers a question, which is put away first",
	"runOverQuestion":          "answers no only: it sends Esc, then n, to the question under the : line to put it away before the line runs",
	"autopilotKey":             "reached only while oneState says ovAutopilot asks, through updateKeyOnce's gate",
	"closeKey":                 "reached only while closeState asks, through updateKeyOnce's gate",
	"closeAllKey":              "reached only while oneState says ovCloseAll asks, through updateKeyOnce's gate",
	"quitAnswer":               "reached only while quitQuestion asks, through updateKeyOnce's gate",
	"agentsPromptKey":          "reached only while agentsview's prompt asks, through updateKeyOnce's gate",
	"requestKey":               "reached only while oneState says ovRequest asks, through updateKeyOnce's gate",
	"ownAnswer":                "reached only while lineEdit asks, through updateKeyOnce's gate",
	"projectAskKey":            "reached only while projectAsker asks, through updateKeyOnce's gate",
	"pauseAllKey":              "reached only while oneState says ovPauseAll asks, through updateKeyOnce's gate",
	"sweepKey":                 "reached only while oneState says ovSweep asks, through updateKeyOnce's gate",
	"handleSwitcherConfirmKey": "reached only while the switcher asks, through updateKeyOnce's gate",
	"inboxKey":                 "the inbox asks nothing of QuestionOpen: it calls answerRefused itself before inboxRowAnswer",
	"inboxRowAnswer":           "called only from inboxKey, after answerRefused",
	"answerCloseHolds":         "answers nothing: it refuses y, n, Enter and digits right behind the choices closing by a move",
	"burstGroupTakes":          "answers nothing: it holds y and n on a request row for the gap, so a key right behind them is seen",
	"burstFlush":               "answers nothing itself: it hands each key of a read to updateKeyOnce, where the gate is",
	"burstStep":                "answers nothing: it sorts a read's keys into safe and unsafe",
	"loneHeld":                 "answers nothing: it decides which keys wait the gap",
	"lineKeyInText":            "answers nothing: the : line's text keys",
	"lineKeyIsText":            "answers nothing: the : line's text keys",
	"lineReadEdits":            "answers nothing: counts a read's editing keys",
	"lineHeldTakes":            "answers nothing: holds an Enter on the : line, which runs it through updateKeyOnce",
	"replyHeldTakes":           "answers nothing: drops keys typed after an r that did nothing",
	"handleLineKey":            "Enter runs the : line; the line's own y/n (lineEdit.ask) is a question, so it is reached through the gate",
	"handleClaudePromptKey":    "Enter submits a text box; the prompt's questions are agentsview's, reached through the gate",
	"leftList":                 "n and Enter move or open on the list, answering nothing",
	"plainMotion":              "n is a motion (next match), answering nothing",
	"oneScreenKey":             "Enter opens the row under the cursor, answering nothing",
	"pipelineKey":              "Enter opens a pipeline row, answering nothing",
	"searchKey":                "Enter runs a search or goes to a result's agent, answering nothing",
	"handleHelpKey":            "Enter closes the key list, answering nothing",
	"guidePanelKey":            "Enter and n move in the Guide, answering nothing",
	"homePanelKey":             "Enter opens a Home row; y and n answer the offer of a new Arbor, which calls answerRefused itself",
	"settingsOwnsVimKey":       "n is the Identities tab's key for a new identity, answering nothing",
	"handleSwitcherKey":        "Enter opens a project; the switcher's remove question is reached through the gate",
	"handleSwitcherInputKey":   "Enter submits the folder or the name being typed, answering nothing",
	"remoteBoxKey":             "y answers the remote close question, reached only while remoteActState asks, through updateKeyOnce's gate",
	"remoteReplyKey":           "Enter sends the remote reply box's text, answering nothing",
	"remoteStartKey":           "Enter starts or changes a line of the remote start picker, reached only while remoteActState asks, through updateKeyOnce's gate",
	"clickedHint":              "a click hands Enter to Update as a key press, through updateKeyOnce's gate, and only while nothing asks (mouseCalm)",
	"clickHome":                "a click hands Enter to Update as a key press, through updateKeyOnce's gate, and only while nothing asks (mouseCalm)",
	"clickList":                "a click hands Enter to Update as a key press, through updateKeyOnce's gate, and only while nothing asks (mouseCalm)",
	"clickPipeline":            "a click hands Enter to Update as a key press, through updateKeyOnce's gate, and only while nothing asks (mouseCalm)",
}

var answerLiterals = map[string]bool{"\"y\"": true, "'y'": true, "\"n\"": true, "'n'": true, "\"enter\"": true}

var gatedItself = map[string]bool{"inboxKey": true}

var calledOnlyFrom = map[string]string{"inboxRowAnswer": "inboxKey"}

func TestEveryAnswerKeyGoesThroughTheGate(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	handles := map[string]bool{}
	callers := map[string][]string{}
	gated := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fd, func(x ast.Node) bool {
				switch x := x.(type) {
				case *ast.BasicLit:
					if answerLiterals[x.Value] {
						handles[fd.Name.Name] = true
					}
				case *ast.SelectorExpr:
					if x.Sel.Name == "KeyEnter" {
						handles[fd.Name.Name] = true
					}
				case *ast.CallExpr:
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
						callers[sel.Sel.Name] = append(callers[sel.Sel.Name], fd.Name.Name)
						if sel.Sel.Name == "answerRefused" {
							gated[fd.Name.Name] = true
						}
					}
				}
				return true
			})
		}
	}
	for name := range handles {
		if _, ok := answerHandlers[name]; !ok {
			t.Errorf("%s handles y, n or Enter: an answer key must pass the gate (answerRefused): reach it only while a QuestionOpen() view asks, or call answerRefused, then name it in answerHandlers", name)
		}
	}
	for name := range answerHandlers {
		if !handles[name] {
			t.Errorf("%s is in answerHandlers but handles no y, n or Enter any more: take it out", name)
		}
	}
	for name := range gatedItself {
		if !gated[name] {
			t.Errorf("%s no longer calls answerRefused", name)
		}
	}
	for name, only := range calledOnlyFrom {
		for _, c := range callers[name] {
			if c != only {
				t.Errorf("%s is called from %s, not only from %s, where the gate is", name, c, only)
			}
		}
	}
}

func TestARequestUnderACursorNeverMovedAnswersOnItsRow(t *testing.T) {
	in := &inboxview.State{Open: true, Requests: []inboxview.Item{{Kind: inboxview.KindRequest, ID: "request:r1"}}}
	if !requestUnderCursor(in, in.Items(nil)) {
		t.Error("the only row is a request and the cursor was never moved: y and n there must go through the gate")
	}
	in.Point("request:gone")
	if !requestUnderCursor(in, in.Items(nil)) {
		t.Error("the cursor's row went and it fell on the request: y and n there must go through the gate")
	}
	needs := []inboxview.Item{{Kind: inboxview.KindNeeds, ID: "agent:a"}}
	in.Point("")
	if requestUnderCursor(in, in.Items(needs)) {
		t.Error("an agent that needs you is under the cursor, not a request")
	}
}

func TestEveryAskerIsOpenedSomewhereInTheWalk(t *testing.T) {
	seen := map[string]bool{}
	opened := map[string]bool{}
	for _, q := range openQuestions {
		t.Run(q.name, func(t *testing.T) {
			m, _ := q.open(t)
			for _, a := range m.questionAskers() {
				name := fmt.Sprintf("%T", a)
				seen[name] = true
				if a.QuestionOpen() {
					opened[name] = true
				}
			}
		})
	}
	for name := range seen {
		if !opened[name] {
			t.Errorf("%s asks questions that no entry of openQuestions opens: add one to the walk", name)
		}
	}
}
