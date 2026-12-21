package tracking

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// mutants are small changes to the rule, one condition each (found in review): every one must make some test of this package fail, so no condition
// (file is relative to this package; "../workspace/requests.go" works too)
// of a table is left that no test pins. A new condition gets a mutant here
// and a case that kills it.
var mutants = []struct{ file, old, new string }{
	{"reconcile.go", "			case starting:", "			case false && starting:"},
	{"record.go", "keep := from.Process.ReplacedPID > 1 &&", "keep := false &&"},
	{"record.go", " && claudeOf(from).Same(claudeOf(to))", ""},
	{"record.go", "claudeOf(from).Same(claudeOf(to))", "claudeOf(from).PID == claudeOf(to).PID"},
	{"record.go", " && to.Process.ReplacedPID == 0", ""},
	{"record.go", " && sameStand(from, to)", ""},
	{"record.go", "return Current(a) == Current(b) && ", "return "},
	{"record.go", "a.Paused == b.Paused && ", ""},
	{"record.go", " && a.StoppedByRestart == b.StoppedByRestart", ""},
	{"record.go", "	CarryReplaced(dst, &was)", "	_ = was"},
	{"starting.go", "return o.LiveKey == \"tmux:\"+o.Process.TmuxSession && ", "return "},
	{"starting.go", "f.Process.TmuxSession == o.Process.TmuxSession &&\n", "\n"},
	{"starting.go", "f.Process.TmuxPane == o.Process.TmuxPane && ", ""},
	{"starting.go", " && claudeOf(o).Same(claudeOf(f))", ""},
	{"starting.go", "claudeOf(o).Same(claudeOf(f))", "claudeOf(o).PID == claudeOf(f).PID"},
	{"reconcile.go", "			if !startingOwn(records, l) {", "			if true {"},
	{"reconcile.go", "			if !startingOwn(records, l) {", "			if !starting {"},
	{"reconcile.go", "		case !r.Starting:\n", "		case false:\n"},
	{"reconcile.go", "		case l.Conv != \"\" && l.Conv == r.Facts.Conv:", "		case false:"},
	{"reconcile.go", "		case r.Facts.Pane.Session != \"\" && l.TmuxKey == \"tmux:\"+r.Facts.Pane.Session:", "		case false:"},
	{"reconcile.go", "		case r.Facts.Pane.Session != \"\" && l.TmuxKey == \"tmux:\"+r.Facts.Pane.Session:", "		case r.Facts.Pane.Session != \"\" && tmuxdesk.PlainName(l.TmuxKey) == \"tmux:\"+tmuxdesk.PlainName(r.Facts.Pane.Session):"},
	{"reconcile.go", "ok && ix.NameKept(name) {", "ok && false && ix.NameKept(name) {"},
	{"index.go", "		if r.KeepsName && r.Pane.Session != \"\" {", "		if r.Pane.Session != \"\" {"},
	{"record.go", "KeepsName: HoldsName(n) && !LiveClaim(n),", "KeepsName: !LiveClaim(n),"},
	{"record.go", "KeepsName: HoldsName(n) && !LiveClaim(n),", "KeepsName: HoldsName(n),"},
	{"reconcile.go", "		if !r.Starting {\n			continue", "		if false {\n			continue"},
	{"reconcile.go", `		if l.Conv != "" && l.Conv == r.Facts.Conv {`, `		if false {`},
	{"reconcile.go", `		if l.Conv != "" && l.Conv == r.Facts.Conv {`, `		if l.Conv == r.Facts.Conv {`},
	{"reconcile.go", "tmuxdesk.PlainName(name) == tmuxdesk.PlainName(r.Facts.Pane.Session)", "tmuxdesk.PlainName(name) != \"\" && name == r.Facts.Pane.Session"},
	// The two "not empty" guards of the name match matter only together
	// (with one dropped, the other still keeps an empty name from matching).
	{"reconcile.go", `if name != "" && r.Facts.Pane.Session != "" && tmuxdesk.PlainName`, `if tmuxdesk.PlainName`},
	{"reconcile.go", "tmuxdesk.PlainName(name) == tmuxdesk.PlainName(r.Facts.Pane.Session)", "tmuxdesk.PlainName(name) == r.Facts.Pane.Session"},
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
	{"index.go", `return noted && old.Known() && start == old.Start`, `return (noted || !noted) && old.Known() && start == old.Start`},
	{"index.go", `if (v.Row == "2" || v.Row == "1") && provablyReplaced(r, s, ps) {`, `if v.Row == "2" || v.Row == "1" {`},
	{"index.go", `if (v.Row == "2" || v.Row == "1") && provablyReplaced(r, s, ps) {`, `if v.Row == "2" && provablyReplaced(r, s, ps) {`},
	{"index.go", `if start, known = lookup(ps, s.Proc.PID); known && start == "" {`, `if start, known = lookup(ps, s.Proc.PID); false && known {`},
	{"index.go", `		if r.Pane.ID == "" || r.Pane.ID != s.Pane.ID {
			return false
		}`, `		if r.Pane.ID == "" {
			return false
		}`},
	{"index.go", `return ok && !bound && !r.Live`, `return ok && !bound && (r.Live || !r.Live)`},
	{"index.go", `		if k != recordKey(project, node) {`, `		if k == k {`},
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
		return Verdict{No, "5b"}`, `	case false && running == r.Claude.Start:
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
	{"binds.go", `	return conv != "" && (conv == r.Conv || slices.Contains(r.Convs, conv))`, `	return conv != "" && (conv == r.Conv || slices.Contains(r.Convs[:0], conv))`},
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
	{"../tree/names.go", `session != "" && !endedByYou && status`, `session != "" && status`},
	{"../tree/names.go", `!endedByYou && status != StatusKilled && status != StatusFolded`, `!endedByYou && status != StatusFolded`},
	{"names.go", `		if h != self {`, `		if false && h != self {`},
	{"names.go", `func (b NameBook) FreeAgain(name string) bool { return len(b[name]) <= 1 }`, `func (b NameBook) FreeAgain(name string) bool { return true }`},
	{"names.go", `			if !containsHolder(b[name], h) {`, `			if true {`},
	{"names.go", `	if name == "" || free(name) {`, `	if name == "" {`},
	{"names.go", `		if cand := base + "-" + strconv.Itoa(i); free(cand) {`, `		if cand := base + "-" + strconv.Itoa(i); true {`},
	{"names.go", `	if p := tmuxdesk.ClashPlainName(name, asked); p != "" {`, `	if p := tmuxdesk.PlainName(name); p != "" {`},
	{"names.go", `	if p := tmuxdesk.ClashPlainName(name, asked); p != "" {`, `	if p := tmuxdesk.ClashPlainName(name, asked); false && p != "" {`},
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
	// Which records and listings the rule binds by process (kinds.go).
	{"kinds.go", "	return programs.ByRuntime(runtime).Tracking == programs.TrackByProcess", "	return programs.ByRuntime(runtime).Tracking != programs.TrackNone"},
	{"kinds.go", "	return n != nil && n.Type == tree.NodeAgent && ListsByProcess(n.AgentRuntime)", "	return n != nil && ListsByProcess(n.AgentRuntime)"},
	{"kinds.go", `	case k.IsClaudeCode() && strings.HasPrefix(n.ClaudeID, "tmux:"):`, `	case strings.HasPrefix(n.ClaudeID, "tmux:"):`},
	{"record.go", "	if learn {", "	if false {"},
	{"record.go", "	if learn {", "	if true {"},
	{"record.go", "return listed.Known() && listed.PID != first.PID && ", "return listed.PID != first.PID && "},
	{"record.go", "return listed.Known() && listed.PID != first.PID && ", "return listed.Known() && "},
	{"record.go", " && qualifying == 1 && ", " && qualifying >= 1 && "},
	{"record.go", " && qualifying == 1 && ", " && qualifying <= 1 && "},
	{"record.go", "(startConv == \"\" || conv == startConv)", "true"},
	{"record.go", "(startConv == \"\" || conv == startConv)", "(conv == startConv)"},
	{"index.go", "		if r.Pane.ID != \"\" && r.Pane.First.PID > 1 {", "		if r.Pane.First.PID > 1 {"},
	{"index.go", "		if r.Pane.ID != \"\" && r.Pane.First.PID > 1 {", "		if r.Pane.ID != \"\" {"},
	{"index.go", "		if bound && r.Project == b.Project && r.Node == b.Node {", "		if bound && r.Project == b.Project && r.Node == b.Node && false {"},
	{"index.go", "		if bound && r.Project == b.Project && r.Node == b.Node {", "		if bound && r.Node == b.Node {"},
	{"index.go", "		if bound && r.Project == b.Project && r.Node == b.Node {", "		if bound && r.Project == b.Project {"},
	{"index.go", "r.Pane.ID == p.ID && r.Pane.First.PID == p.First.PID && ", "r.Pane.First.PID == p.First.PID && "},
	{"index.go", "r.Pane.ID == p.ID && r.Pane.First.PID == p.First.PID && ", "r.Pane.ID == p.ID && "},
	{"index.go", " && agree(r.Pane.First.Start, p.First.Start) && ", " && "},
	{"index.go", " && agree(r.Pane.Server, p.Server) {", " {"},
	{"index.go", "func agree(a, b string) bool { return a == \"\" || b == \"\" || a == b }", "func agree(a, b string) bool { return a == b }"},
	{"record.go", "	if listed.PID == w.Pane.First.PID && w.Pane.First.Start == \"\" {", "	if w.Pane.First.Start == \"\" {"},
	{"record.go", "	if listed.PID == w.Pane.First.PID && w.Pane.First.Start == \"\" {", "	if listed.PID == w.Pane.First.PID {"},
	{"kinds.go", "programs.ByRuntime(n.AgentRuntime).Tracking == programs.TrackNone", "programs.ByRuntime(n.AgentRuntime).Tracking != programs.TrackByProcess"},
	{"kinds.go", "return n != nil && n.Type == tree.NodeAgent && programs.ByRuntime", "return n != nil && programs.ByRuntime"},
	{"index.go", "	if asked.IsZero() {", "	if false {"},
	{"index.go", "r.Pane.ID == p.ID && agree(r.Pane.Server, p.Server) && !r.Written", "agree(r.Pane.Server, p.Server) && !r.Written"},
	{"index.go", " && agree(r.Pane.Server, p.Server) && !r.Written", " && !r.Written"},
	{"index.go", "!r.Written.Before(asked.Add(-time.Second))", "!r.Written.Before(asked)"},
	{"index.go", "!r.Written.Before(asked.Add(-time.Second)) && ", ""},
	{"index.go", "!(bound && r.Node == b.Node && r.Project == b.Project)", "true"},
	{"index.go", "!(bound && r.Node == b.Node && r.Project == b.Project)", "!(bound && r.Node == b.Node)"},
	{"index.go", "!(bound && r.Node == b.Node && r.Project == b.Project)", "!(bound && r.Project == b.Project)"},
	// The origin table's marks (origin.go): every one must hold.
	{"origin.go", `	return m.Project != "" && m.KnownProject && m.OnlyArborFlags && m.PromptFiles == 1 && m.PromptForSession && m.AloneInConv`, `	return m.Project != "" && m.KnownProject && m.OnlyArborFlags && m.PromptForSession && m.AloneInConv`},
	{"copies.go", "\treturn BindsByProcess(n) &&\n", "\treturn true &&\n"},
	{"copies.go", "\t\tCurrent(n) &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tn.StoppedByRestart &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\t!n.Paused &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\t!n.Outside &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tlen(n.ChildrenIDs) == 0 &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tn.ResumeID != \"\" &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tn.ClaudeID != \"\" &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.TmuxSession != \"\" &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.TmuxPane != \"\" &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.ProcServer != \"\" &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.TmuxPID > 1 &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.AgentPID == p.TmuxPID &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.ProcAt > 0 &&\n", "\t\ttrue &&\n"},
	{"copies.go", "\t\tp.ReplacedPID == 0\n}", "\t\ttrue\n}"},
	{"copies.go", "claimed(g[0].ResumeID) || ", ""},
	{"copies.go", " || anyPointed(g, pointed)", ""},
	{"copies.go", "if n.Process.ProcAt > kept.Process.ProcAt {", "if n.Process.ProcAt >= kept.Process.ProcAt {"},
	{"copies.go", "if n.Process.ProcAt > kept.Process.ProcAt {", "if n.Process.ProcAt < kept.Process.ProcAt {"},
	{"copies.go", "\tdelete(fields, \"proc_at\")\n", "\n"},
	{"copies.go", "if err := keepRemoved(path, project, copies, time.Now()); err != nil {", "if err := keepRemoved(path, project, copies, time.Now()); false && err != nil {"},
	{"copies.go", "if err := log(text); err != nil {", "if err := log(text); false && err != nil {"},
	{"copies.go", "\t\tif kept[project+\"\\x00\"+string(record)] {", "\t\tif false && kept[project+\"\\x00\"+string(record)] {"},
	{"copies.go", "if len(old) > 0 && old[len(old)-1] != '\\n' {", "if false {"},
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
		mutated := filepath.Join(tmp, strconv.Itoa(i)+"-"+filepath.Base(m.file))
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
