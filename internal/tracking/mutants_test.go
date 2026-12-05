package tracking

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// mutants are small changes to the rule, one condition each (found in review): every one must make some test of this package fail, so no condition
// of a table is left that no test pins. A new condition gets a mutant here
// and a case that kills it.
var mutants = []struct{ file, old, new string }{
	{"reconcile.go", `Moving: ix.Replacing(project, n) || r.WrittenAfterPoll,`, `Moving: ix.Replacing(project, n),`},
	{"reconcile.go", `		case !ok && ix.Undecided(l.ListID):`, `		case false:`},
	{"reconcile.go", `Bound: bound && !r.ByKey && !r.HereOnly,`, `Bound: bound && !r.ByKey,`},
	{"reconcile.go", `!(r.Facts.Keyed || r.Facts.Legacy && r.Gone || l.NoProc)`, `!(r.Facts.Keyed || r.Facts.Legacy && r.Gone)`},
	{"reconcile.go", `if !r.Ended || followed[r.Facts.Node]`, `if followed[r.Facts.Node]`},
	{"reconcile.go", `			if !ok {
				keep, drop, ok = listedClaim(claims, l.ListID)
			}`, `			if false {
				keep, drop, ok = listedClaim(claims, l.ListID)
			}`},
	{"reconcile.go", `if fate := FateOf(probe); fate != Missing {`, `if fate := FateOf(probe); fate == Running {`},
	{"index.go", `return noted && old.Known() && start == old.Start`, `return noted && old.Known()`},
	{"index.go", `return noted && old.Known() && start == old.Start`, `return old.Known() && start == old.Start`},
	{"index.go", `if (v.Row == "2" || v.Row == "1") && provablyReplaced(r, s, ps) {`, `if v.Row == "2" || v.Row == "1" {`},
	{"index.go", `if (v.Row == "2" || v.Row == "1") && provablyReplaced(r, s, ps) {`, `if v.Row == "2" && provablyReplaced(r, s, ps) {`},
	{"index.go", `if start, known = lookup(ps, s.Proc.PID); known && start == "" {`, `if start, known = lookup(ps, s.Proc.PID); false {`},
	{"index.go", `		if r.Pane.ID == "" || r.Pane.ID != s.Pane.ID {
			return false
		}`, `		if r.Pane.ID == "" {
			return false
		}`},
	{"index.go", `return ok && !bound && !r.Live`, `return ok && !bound`},
	{"index.go", `		if k != recordKey(project, node) {`, `		if true {`},
	{"index.go", `		return r.Claude.Same(p)`, `		return r.Claude.PID == p.PID`},
	{"index.go", `if !ok && len(ix.conflicts[listID]) == 0 {`, `if false {`},
	{"index.go", `		if len(replacedBy) == 1 {`, `		if len(replacedBy) >= 1 {`},
	{"index.go", `if _, bound := ix.bound[s.ListID]; bound || len(ix.conflicts[s.ListID]) > 0 || s.Source != Local {`, `if len(ix.conflicts[s.ListID]) > 0 || s.Source != Local {`},
	{"index.go", `if (r.Keyed || s.Proc.PID <= 1) && r.Live && r.ListID != "" && r.ListID == s.ListID {`, `if (r.Keyed || s.Proc.PID <= 1) && r.ListID != "" && r.ListID == s.ListID {`},
	{"index.go", `if (r.Keyed || s.Proc.PID <= 1) && r.Live && r.ListID != "" && r.ListID == s.ListID {`, `if r.Keyed && r.Live && r.ListID != "" && r.ListID == s.ListID {`},
	{"index.go", `		default:
			ix.conflicts[s.ListID] = keyed`, `		default:
			ix.bound[s.ListID] = keyed[0]`},
	{"binds.go", `if s.Source != Local || s.Proc.PID <= 1 {`, `if s.Proc.PID <= 1 {`},
	{"binds.go", `	if !r.Live {
		return Verdict{No, "1"}`, `	if false {
		return Verdict{No, "1"}`},
	{"binds.go", `r.Replacing.PID > 1 && r.Replacing.PID == proc.PID &&`, `false && r.Replacing.PID == proc.PID &&`},
	{"binds.go", `		case !known || proc.Start == "":
			return Verdict{Unknown, "7"}
		case proc.Start == r.Claude.Start:`, `		case !known:
			return Verdict{Unknown, "7"}
		case proc.Start == r.Claude.Start:`},
	{"binds.go", `		case proc.Start == r.Claude.Start:
			return Verdict{Yes, "3"}`, `		case true:
			return Verdict{Yes, "3"}`},
	{"binds.go", `		case !r.Pane.SamePlace(s.Pane) || !r.inConversation(s.Conv):
			return Verdict{No, "4"}`, `		case !r.Pane.SamePlace(s.Pane):
			return Verdict{No, "4"}`},
	{"binds.go", `		case !r.Pane.SamePlace(s.Pane) || !r.inConversation(s.Conv):
			return Verdict{No, "4"}`, `		case !r.inConversation(s.Conv):
			return Verdict{No, "4"}`},
	{"binds.go", `	if r.FirstClaudeSeen || !r.Pane.SamePlace(s.Pane) || !r.Pane.First.Known() {`, `	if !r.Pane.SamePlace(s.Pane) || !r.Pane.First.Known() {`},
	{"binds.go", `	if r.FirstClaudeSeen || !r.Pane.SamePlace(s.Pane) || !r.Pane.First.Known() {`, `	if r.FirstClaudeSeen || !r.Pane.First.Known() {`},
	{"binds.go", `	if r.FirstClaudeSeen || !r.Pane.SamePlace(s.Pane) || !r.Pane.First.Known() {`, `	if r.FirstClaudeSeen || !r.Pane.SamePlace(s.Pane) {`},
	{"binds.go", `		if !known || proc.Start == "" {
			return Verdict{Unknown, "7"}, true
		}
		if proc.Start != r.Pane.First.Start {`, `		if false {
			return Verdict{Unknown, "7"}, true
		}
		if proc.Start != r.Pane.First.Start {`},
	{"binds.go", `		if proc.Start != r.Pane.First.Start {
			return Verdict{No, "4"}, true`, `		if false {
			return Verdict{No, "4"}, true`},
	{"binds.go", `		if r.Written.IsZero() || at.IsZero() {`, `		if at.IsZero() {`},
	{"binds.go", `		if at.Before(r.Written.Add(-time.Second)) || at.After(r.Written.Add(LaunchWindow)) {`, `		if at.After(r.Written.Add(LaunchWindow)) {`},
	{"binds.go", `		if at.Before(r.Written.Add(-time.Second)) || at.After(r.Written.Add(LaunchWindow)) {`, `		if at.Before(r.Written.Add(-time.Second)) {`},
	{"binds.go", `	if r.Claude.Known() && r.Pane.SamePlace(s.Pane) && r.inConversation(s.Conv) {
		return relaunched`, `	if r.Claude.Known() && r.inConversation(s.Conv) {
		return relaunched`},
	{"binds.go", `	if r.Claude.Known() && r.Pane.SamePlace(s.Pane) && r.inConversation(s.Conv) {
		return relaunched`, `	if r.Claude.Known() && r.Pane.SamePlace(s.Pane) {
		return relaunched`},
	{"binds.go", `	if !known || proc.Start == "" {
		return Verdict{Unknown, "7"} // a process is`, `	if false {
		return Verdict{Unknown, "7"} // a process is`},
	{"binds.go", `	case !known:
		return Verdict{Unknown, "7"}
	case running == r.Claude.Start:`, `	case false:
		return Verdict{Unknown, "7"}
	case running == r.Claude.Start:`},
	{"binds.go", `	case running == r.Claude.Start:
		return Verdict{No, "5b"}`, `	case false:
		return Verdict{No, "5b"}`},
	{"binds.go", `		if v.Answer == Yes && (!known || proc.Start == "") {`, `		if false {`},
	{"binds.go", `		r.Pane.ID != "" && s.Pane.ID == r.Pane.ID && r.Pane.Session != "" && s.Pane.Session == r.Pane.Session`, `		r.Pane.ID != "" && s.Pane.ID == r.Pane.ID && r.Pane.Session != ""`},
	{"binds.go", `	if !same || r.ServerChanged || r.Conv != "" && !r.inConversation(s.Conv) {`, `	if !same || r.Conv != "" && !r.inConversation(s.Conv) {`},
	{"binds.go", `	if !same || r.ServerChanged || r.Conv != "" && !r.inConversation(s.Conv) {`, `	if !same || r.ServerChanged {`},
	{"binds.go", `	if !same || r.ServerChanged || r.Conv != "" && !r.inConversation(s.Conv) {`, `	if !same || r.ServerChanged || !r.inConversation(s.Conv) {`},
	{"binds.go", `		r.Pane.SamePlace(s.Pane) && r.Pane.Session == s.Pane.Session
`, `		r.Pane.Session == s.Pane.Session
`},
	{"binds.go", `		r.Pane.SamePlace(s.Pane) && r.Pane.Session == s.Pane.Session
`, `		r.Pane.SamePlace(s.Pane)
`},
	{"binds.go", `	if !same || r.Conv != "" && !r.inConversation(s.Conv) {`, `	if !same {`},
	{"binds.go", `	return conv != "" && (conv == r.Conv || slices.Contains(r.Convs, conv))`, `	return conv != "" && conv == r.Conv`},
	{"facts.go", `func (p Pane) SamePlace(o Pane) bool {
	return p.Server != "" && p.ID != "" && p.Server == o.Server && p.ID == o.ID`, `func (p Pane) SamePlace(o Pane) bool {
	return p.Server != "" && p.ID != "" && p.ID == o.ID`},
	{"facts.go", `func (p Proc) Same(o Proc) bool { return p.Known() && p.PID == o.PID && p.Start == o.Start }`, `func (p Proc) Same(o Proc) bool { return p.Known() && p.PID == o.PID }`},
	{"origin.go", `	case f.NotAgent || s.Source != Local:`, `	case f.NotAgent:`},
	{"origin.go", `	case f.Bound != nil && !f.Outside:
		return ByRecord`, `	case f.Bound != nil:
		return ByRecord`},
	{"origin.go", `		if j.Used || !j.Pane.SamePlace(s.Pane) || !j.Pane.First.Known() {`, `		if !j.Pane.SamePlace(s.Pane) || !j.Pane.First.Known() {`},
	{"origin.go", `		if j.Used || !j.Pane.SamePlace(s.Pane) || !j.Pane.First.Known() {`, `		if j.Used || !j.Pane.First.Known() {`},
	{"origin.go", `s.Proc.Start != "" && s.Proc.Start == j.Pane.First.Start {`, `s.Proc.Start != "" {`},
	{"origin.go", `			!at.Before(j.Written.Add(-time.Second)) && !at.After(j.Written.Add(LaunchWindow)) {`, `			!at.After(j.Written.Add(LaunchWindow)) {`},
	{"origin.go", `			!at.Before(j.Written.Add(-time.Second)) && !at.After(j.Written.Add(LaunchWindow)) {`, `			!at.Before(j.Written.Add(-time.Second)) {`},
	{"origin.go", `	return m.Project != "" && m.KnownProject &&`, `	return m.KnownProject &&`},
	{"index.go", `	if _, bound := ix.bound[listID]; bound || len(ix.conflicts[listID]) > 0 {
		return RecordFacts{}, false`, `	if len(ix.conflicts[listID]) > 0 {
		return RecordFacts{}, false`},
	{"origin.go", `m.KnownProject && m.OnlyArborFlags`, `m.OnlyArborFlags`},
	{"origin.go", `m.OnlyArborFlags && m.PromptFiles == 1`, `m.PromptFiles == 1`},
	{"origin.go", `m.PromptFiles == 1 && m.PromptForSession`, `m.PromptForSession`},
	{"origin.go", `m.PromptForSession && m.AloneInConv`, `m.PromptForSession`},
	{"origin.go", `	case f.OnServer && s.Pane.ID != "":`, `	case s.Pane.ID != "":`},
	{"fate.go", `	case !f.Live, f.Moving:`, `	case !f.Live:`},
	{"fate.go", `	case !f.Live, f.Moving:`, `	case f.Moving:`},
	{"fate.go", `	case f.Unknown:
		return Wait`, `	case false:
		return Wait`},
	{"fate.go", `	case !f.ProcKnown:
		return Wait`, `	case false:
		return Wait`},
	{"fate.go", `	case f.ProcAlive:
		return Wait`, `	case false:
		return Wait`},
	{"fate.go", `	case f.Misses+1 < f.MissesToEnd:`, `	case f.Misses < f.MissesToEnd:`},
	{"fate.go", `	case f.CanResume && (!f.SeenAlive || !f.ServerSame):`, `	case !f.SeenAlive || !f.ServerSame:`},
	{"fate.go", `	case f.CanResume && (!f.SeenAlive || !f.ServerSame):`, `	case f.CanResume && !f.ServerSame:`},
	{"fate.go", `	case f.CanResume && (!f.SeenAlive || !f.ServerSame):`, `	case f.CanResume && !f.SeenAlive:`},
	{"index.go", `	if src != Local {
		return "", "", false`, `	if false {
		return "", "", false`},
	{"index.go", `		case 1:
			ix.bound[s.ListID] = yes[0]`, `		case 1, 2, 3:
			ix.bound[s.ListID] = yes[0]`},
	{"index.go", `		if len(ids) == 1 {`, `		if len(ids) >= 1 {`},
	{"index.go", `			for _, r := range yes {
				ix.unknown[recordKey(r.Project, r.Node)] = true
			}`, `			for range yes {
			}`},
	{"index.go", `			if r.Project == originProject {`, `			if r.Project != originProject {`},
	{"index.go", `			case r.Written.Equal(claims[pick].Written):
				return keep, nil, false`, `			case false:
				return keep, nil, false`},
	{"names.go", `	case (f.Origin == ByJournal || f.Origin == ByMarks) && f.OriginProject != "":`, `	case f.Origin == ByJournal && f.OriginProject != "":`},
	{"names.go", `	case f.RecordProject != "":`, `	case false:`},
	{"names.go", `	case f.Filed != "":`, `	case false:`},
	{"names.go", `	if f.AloneInHome && f.HomeSession != "" {`, `	if f.HomeSession != "" {`},
	{"binds.go", `	same := r.Pane.First.PID > 1 && s.Proc.PID == r.Pane.First.PID &&
		r.Pane.ID != ""`, `	same := r.Pane.First.PID > 1 &&
		r.Pane.ID != ""`},
	{"binds.go", `	same := r.Pane.First.PID > 1 && s.Proc.PID == r.Pane.First.PID &&
		r.Pane.SamePlace`, `	same := r.Pane.First.PID > 1 &&
		r.Pane.SamePlace`},
	{"binds.go", `	case !r.Direct && s.Pane.First.Same(r.Pane.First):`, `	case s.Pane.First.Same(r.Pane.First):`},
	{"binds.go", `	case !r.Direct && s.Pane.First.Same(r.Pane.First):`, `	case !r.Direct && s.Pane.First.PID == r.Pane.First.PID:`},
	// The name table (names.go, agent-tracking.md, "Names a record keeps").
	{"names.go", `	return n != nil && n.Type == tree.NodeAgent && n.Process.TmuxSession != "" && !n.EndedByYou &&`, `	return n != nil && n.Type == tree.NodeAgent && n.Process.TmuxSession != "" &&`},
	{"names.go", `		n.Status != tree.StatusKilled && n.Status != tree.StatusFolded`, `		n.Status != tree.StatusFolded`},
	{"names.go", `		if h != self {`, `		if false {`},
	{"names.go", `func (b NameBook) FreeAgain(name string) bool { return len(b[name]) <= 1 }`, `func (b NameBook) FreeAgain(name string) bool { return true }`},
	{"names.go", `			if !containsHolder(b[name], h) {`, `			if true {`},
	{"names.go", `	if name == "" || free(name) {`, `	if name == "" {`},
	{"names.go", `		if cand := plain + "-" + strconv.Itoa(i); free(cand) {`, `		if cand := plain + "-" + strconv.Itoa(i); true {`},
	{"names.go", `		if json.Unmarshal(data, &file) != nil {
			return book, false
		}`, `		if json.Unmarshal(data, &file) != nil {
			return book, true
		}`},
	// Held, Stopped and the record checks (index.go, record.go).
	{"index.go", `			if s.Source == Local && holds(r, s, ix.procs[s.ListID]) {`, `			if s.Source == Local {`},
	{"index.go", `		return r.Claude.PID == p.PID && r.Pane.ID == s.Pane.ID && r.Pane.Session == s.Pane.Session`, `		return r.Claude.PID == p.PID`},
	{"record.go", `	return n != nil && LiveClaim(n) && !n.Outside && n.Process.ProcUnknown && n.Process.AgentPID > 1 && n.Process.AgentStart == ""`, `	return n != nil && LiveClaim(n) && !n.Outside && n.Process.AgentPID > 1 && n.Process.AgentStart == ""`},
	{"record.go", `	return n != nil && LiveClaim(n) && !n.Outside && n.Process.ProcUnknown && n.Process.AgentPID > 1 && n.Process.AgentStart == ""`, `	return n != nil && !n.Outside && n.Process.ProcUnknown && n.Process.AgentPID > 1 && n.Process.AgentStart == ""`},
	// The origin table's marks (origin.go): every one must hold.
	{"origin.go", `	return m.Project != "" && m.KnownProject && m.OnlyArborFlags && m.PromptFiles == 1 && m.PromptForSession && m.AloneInConv`, `	return m.Project != "" && m.KnownProject && m.OnlyArborFlags && m.PromptForSession && m.AloneInConv`},
}

// TestEveryMutantIsCaught runs this package's tests once per mutant, with
// the mutated file laid over the real one (go test -overlay), and fails for
// a mutant they all pass. It takes about a minute, so it runs only when
// ARBOR_TRACKING_MUTANTS=1 is set:
//
//	ARBOR_TRACKING_MUTANTS=1 go test ./internal/tracking -run TestEveryMutantIsCaught -v
func TestEveryMutantIsCaught(t *testing.T) {
	if os.Getenv("ARBOR_TRACKING_MUTANTS") != "1" {
		t.Skip("set ARBOR_TRACKING_MUTANTS=1 to run the mutants (about a minute)")
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	for i, m := range mutants {
		path := filepath.Join(dir, m.file)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(src), m.old) != 1 {
			t.Errorf("mutant %d: %s no longer has (exactly once) %q", i, m.file, m.old)
			continue
		}
		mutated := filepath.Join(tmp, m.file)
		if err := os.WriteFile(mutated, []byte(strings.Replace(string(src), m.old, m.new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		overlay, _ := json.Marshal(map[string]map[string]string{"Replace": {path: mutated}})
		ov := filepath.Join(tmp, "overlay.json")
		if err := os.WriteFile(ov, overlay, 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "test", "-count=1", "-short", "-overlay="+ov, ".")
		cmd.Env = append(os.Environ(), "ARBOR_TRACKING_MUTANTS=0")
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("mutant %d survived every test: %s: %q -> %q\n%s", i, m.file, m.old, m.new, out)
		}
	}
}
