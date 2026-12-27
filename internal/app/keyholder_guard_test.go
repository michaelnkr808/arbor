package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
)

func parseFuncs(t *testing.T, dir string) []*ast.FuncDecl {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []*ast.FuncDecl
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, f.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				out = append(out, fd)
			}
		}
	}
	return out
}

func callsIn(n ast.Node) []string {
	var out []string
	ast.Inspect(n, func(x ast.Node) bool {
		if c, ok := x.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
				out = append(out, sel.Sel.Name)
			}
		}
		return true
	})
	return out
}

func bodyOf(t *testing.T, funcs []*ast.FuncDecl, name string) *ast.BlockStmt {
	t.Helper()
	for _, f := range funcs {
		if f.Name.Name == name && receiver(f) == "Model" {
			return f.Body
		}
	}
	t.Fatalf("no %s", name)
	return nil
}

func receiver(f *ast.FuncDecl) string {
	if f.Recv == nil {
		return ""
	}
	if star, ok := f.Recv.List[0].Type.(*ast.StarExpr); ok {
		if id, ok := star.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func saysYesOrNo(f *ast.FuncDecl) bool {
	if receiver(f) != "State" || !f.Name.IsExported() || f.Type.Params.NumFields() != 0 || f.Type.Results.NumFields() != 1 {
		return false
	}
	res, ok := f.Type.Results.List[0].Type.(*ast.Ident)
	return ok && res.Name == "bool"
}

var opensNoBox = map[string]string{
	"agentsview.RemoteChanged":       "whether another computer sent news",
	"agentsview.OnLastNextUp":        "where the cursor is",
	"agentsview.OnlyOtherPrograms":   "which programs are installed",
	"agentsview.NoPrograms":          "which programs are installed",
	"agentsview.ClaudeListUnknown":   "how a read went",
	"agentsview.ClaudeListUnread":    "how a read went",
	"agentsview.PickerCameBack":      "why the start picker is open; PickerOpen says that it is",
	"agentsview.OpenCodeStartInView": "which start is on screen; PickerOpen and PromptOpen say what has the keys",
	"agentsview.TeamOn":              "a setting",
	"agentsview.StartBusy":           "a start under way",
	"agentsview.StartFailed":         "how a start went",
	"agentsview.AnswerAllPending":    "an offer still being looked for; AnswerAllOn says that it is open",
	"agentsview.Polled":              "how a read went",
	"agentsview.Listing":             "a read under way",
	"agentsview.IsShown":             "an agent beside Arbor, in its own pane",
	"agentsview.ProjectReplyOpen":    "ReplyOpen with a project",
	"agentsview.ProjectReplyBusy":    "a message being sent",
	"agentops.RestoreWaiting":        "an R that has asked nothing yet",
	"agentops.RestoreWaitsForStart":  "an R that has asked nothing yet",
	"agentops.CancelRestoreWait":     "ends an R that waits",
	"agentops.RestoreUnread":         "how a read went",
	"agentops.FinishPause":           "ends a pause",
	"agentops.PaneAtEnd":             "how far a pane is scrolled",
	"agentops.StartsUnderWay":        "starts under way",
	"settingsview.MCPAddNaming":      "part of TypesText",
	"settingsview.MCPAddOpen":        "part of TypesText",
	"settingsview.OnMCPList":         "which tab shows",
	"settingsview.MCPAddValues":      "part of TypesText",
	"settingsview.CapturesKeys":      "TypesText and QuestionOpen together",
	"settingsview.OnRolesTab":        "which tab shows",
	"settingsview.CanSearch":         "whether / opens the search",
	"settingsview.SearchOpen":        "part of TypesText",
	"settingsview.HasSections":       "what the page shows",
	"settingsview.Editing":           "part of TypesText",
}

func TestEveryYesOrNoOfAViewIsKnownToTheKeyHolder(t *testing.T) {
	asked := map[string]bool{}
	app := parseFuncs(t, ".")
	for _, name := range callsIn(bodyOf(t, app, "holds")) {
		asked[name] = true
	}
	for _, wrapper := range []string{"reviewPickerOpen", "reviewPaneShowing", "reviewHasKeys"} {
		for _, name := range callsIn(bodyOf(t, app, wrapper)) {
			asked[name] = true
		}
	}
	seen := map[string]bool{}
	for _, dir := range []string{"agentsview", "agentops", "review", "settingsview"} {
		for _, f := range parseFuncs(t, filepath.Join("..", dir)) {
			name := f.Name.Name
			if !saysYesOrNo(f) || asked[name] {
				continue
			}
			id := dir + "." + name
			seen[id] = true
			if opensNoBox[id] == "" {
				t.Errorf("%s is new: ask it in holds (keyholder.go), or say in opensNoBox why it opens nothing that takes keys", id)
			}
		}
	}
	for id := range opensNoBox {
		if !seen[id] {
			t.Errorf("%s is in opensNoBox but is gone, or holds asks it now: take it out", id)
		}
	}
}

var routeSteps = map[string][]keyHolder{
	"oneLabelWait":    {holdLabel},
	"notesHoldFirst":  {holdDiffGone},
	"remoteBoxKey":    {holdRemoteReply, holdRemoteAnswer, holdRemoteStart, holdRemoteClose},
	"questionLineKey": {holdLine},
	"answerAllKey":    {holdAnswerAll},
	"projectAskKey":   {holdProjectAsk},
	"closeKey":        {holdQuitAsk, holdCloseAsk},
	"switcherOpen":    {holdSwitcher, holdSwitcherText, holdSwitcherAsk},
	"agentsPickerKey": {holdStartPicker, holdModelName, holdFiling},
	"reviewHasKeys":   {holdReview, holdReviewPicker, holdReviewAsk},
	"reviewKey":       {holdReview, holdReviewPicker, holdReviewAsk},
	"oneOverlayKey":   {holdRequest, holdRequestText, holdSweep, holdAutopilot, holdCloseAll, holdPauseAll, holdPipeline, holdPipelineDone, holdPipelineSwap, holdSearch, holdSearchText, holdHome, holdGuide, holdUsage, holdBrief, holdTeam, holdMachines},
	"agentsPromptKey": {holdPrompt, holdPromptAsk},
	"open":            {holdLine, holdLineAsk},
}

var routeTakesNoKeys = map[string]string{
	"String":         "the key's own name",
	"heldKeyRefused": "refuses keys while another window holds the project; it asks heldBusy",
	"oneHold":        "refuses a key for what is not drawn yet",
}

func TestEveryStepOfTheKeyRouteIsKnownToTheKeyHolder(t *testing.T) {
	body := bodyOf(t, parseFuncs(t, "."), "routeKey")
	var steps []string
	for _, s := range body.List {
		is, ok := s.(*ast.IfStmt)
		if !ok {
			continue
		}
		if is.Init != nil {
			steps = append(steps, callsIn(is.Init)...)
		}
		steps = append(steps, callsIn(is.Cond)...)
	}
	for _, name := range steps {
		if len(routeSteps[name]) == 0 && routeTakesNoKeys[name] == "" {
			t.Errorf("routeKey gives keys to %s: name what it opens in keyholder.go and in routeSteps", name)
		}
	}
	for name := range routeSteps {
		if !slices.Contains(steps, name) {
			t.Errorf("%s is in routeSteps but routeKey does not ask it any more: take it out", name)
		}
	}
	for name := range routeTakesNoKeys {
		if !slices.Contains(steps, name) {
			t.Errorf("%s is in routeTakesNoKeys but routeKey does not ask it any more: take it out", name)
		}
	}
}

func constsAfter(t *testing.T, first string) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST || gd.Specs[0].(*ast.ValueSpec).Names[0].Name != first {
				continue
			}
			var out []string
			for _, s := range gd.Specs {
				for _, id := range s.(*ast.ValueSpec).Names {
					out = append(out, id.Name)
				}
			}
			return out
		}
	}
	t.Fatalf("no constants start with %s", first)
	return nil
}

func TestTheListSideNeverAsksForTheOpenOverlay(t *testing.T) {
	methods := map[string]*ast.BlockStmt{}
	for _, f := range parseFuncs(t, ".") {
		if receiver(f) == "Model" {
			methods[f.Name.Name] = f.Body
		}
	}
	reach := func(n ast.Node) []string {
		seen := map[string]bool{}
		var out []string
		var walk func(n ast.Node)
		walk = func(n ast.Node) {
			for _, name := range callsIn(n) {
				if body := methods[name]; body != nil && !seen[name] {
					seen[name] = true
					out = append(out, name)
					walk(body)
				}
			}
		}
		walk(n)
		return out
	}
	names := constsAfter(t, "holdNone")
	if keyHolder(len(names)-1) != holdEnd {
		t.Fatalf("%d holders in the source, want %d", len(names)-1, holdEnd)
	}
	asked := 0
	ast.Inspect(methods["holds"], func(n ast.Node) bool {
		c, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		for _, e := range c.List {
			name := e.(*ast.Ident).Name
			if !onListSide.has(keyHolder(slices.Index(names, name))) {
				continue
			}
			asked++
			for _, stmt := range c.Body {
				if slices.Contains(reach(stmt), "listSideOpen") {
					t.Errorf("listSideOpen asks %s, which asks listSideOpen again: an open pipeline would never answer", name)
				}
			}
		}
		return true
	})
	if want := bits.OnesCount64(onListSide[0]) + bits.OnesCount64(onListSide[1]); asked != want {
		t.Errorf("%d of the %d rows of listSideOpen were read", asked, want)
	}
	if !slices.Contains(reach(methods["oneOverlayOpen"]), "listSideOpen") {
		t.Error("oneOverlayOpen does not ask listSideOpen any more: this test guards nothing")
	}
}

func TestEveryOverlayAndRemoteBoxCountsAsOpen(t *testing.T) {
	for o := ovNone + 1; o.name() != ""; o++ {
		m := &Model{}
		m.one.overlay = o
		if !m.anyHolds(ofOverlay) || !m.waitBusy() {
			t.Errorf("the overlay %q opens and nothing in keyholder.go says it has the keys", o.name())
		}
	}
	for mode := remoteNone + 1; int(mode) < len(constsAfter(t, "remoteNone")); mode++ {
		m := &Model{}
		m.remote.mode = mode
		if !m.anyHolds(ofRemote) || !m.waitBusy() {
			t.Errorf("the remote box %d opens and nothing in keyholder.go says it has the keys", mode)
		}
	}
	m := &Model{}
	m.view = common.ViewSettings
	if !m.waitBusy() {
		t.Error("Settings as a view does not count as open")
	}
}
