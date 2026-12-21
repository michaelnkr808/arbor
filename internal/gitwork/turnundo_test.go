package gitwork

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (e *turnEnv) plan(t *testing.T, records []string, left []TurnLeftOut) *TurnUndoPlan {
	t.Helper()
	p, err := e.ts.PlanUndo(ctx, e.repo, records, left)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *turnEnv) apply(t *testing.T, p *TurnUndoPlan) *TurnUndoResult {
	t.Helper()
	res, err := e.ts.ApplyUndo(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func undoLeftovers(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if strings.HasPrefix(d.Name(), ".arbor-undo-") {
			out = append(out, d.Name())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func journals(t *testing.T, e *turnEnv) []string {
	t.Helper()
	js, _ := filepath.Glob(filepath.Join(e.ts.UndoJournalDir(), "undo-*.json"))
	return js
}

func agentTurn(t *testing.T, e *turnEnv) *TurnCapture {
	t.Helper()
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "agent\n")
	if err := os.Remove(filepath.Join(e.repo, "k.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.repo, "n.txt"), "new\n")
	return e.capture(t, base)
}

func TestTurnUndoRestoresDeletesAndRecreates(t *testing.T) {
	e := newTurnEnv(t)
	c := agentTurn(t, e)
	before := gitDirDigest(t, e.repo)
	p := e.plan(t, []string{c.Record}, nil)
	if r, d, rc, rf := p.Counts(); r != 1 || d != 1 || rc != 1 || rf != 0 || len(p.Changed) != 0 {
		t.Fatalf("counts %d %d %d %d changed %v", r, d, rc, rf, p.Changed)
	}
	if !strings.Contains(p.Diff.Text, "-agent") || !strings.Contains(p.Diff.Text, "+a") || !strings.Contains(p.Diff.Text, "+keep") {
		t.Fatalf("reverse diff:\n%s", p.Diff.Text)
	}
	res := e.apply(t, p)
	if res.Stopped != "" || len(res.Done) != 3 {
		t.Fatalf("result %+v", res)
	}
	if readFile(t, filepath.Join(e.repo, "f.txt")) != "a\nb\nc\n" || readFile(t, filepath.Join(e.repo, "k.txt")) != "keep\n" || exists(filepath.Join(e.repo, "n.txt")) {
		t.Fatal("the folder is not back to before the turn")
	}
	sameDigest(t, "undo", before, gitDirDigest(t, e.repo))
	if l := undoLeftovers(t, e.repo); len(l) != 0 {
		t.Fatalf("left in the folder: %v", l)
	}
	if j := journals(t, e); len(j) != 0 {
		t.Fatalf("journal left: %v", j)
	}
	if got := rawGit(t, e.repo, "status", "--porcelain"); got != "" {
		t.Fatalf("status after undo: %q", got)
	}
}

func TestTurnUndoOfAnUndo(t *testing.T) {
	e := newTurnEnv(t)
	c := agentTurn(t, e)
	e.apply(t, e.plan(t, []string{c.Record}, nil))
	u := e.capture(t, c.Base)
	if u.Record == "" {
		t.Fatal("the undo made no record")
	}
	res := e.apply(t, e.plan(t, []string{u.Record}, nil))
	if res.Stopped != "" {
		t.Fatalf("undo of the undo stopped: %+v", res)
	}
	if readFile(t, filepath.Join(e.repo, "f.txt")) != "agent\n" || exists(filepath.Join(e.repo, "k.txt")) || readFile(t, filepath.Join(e.repo, "n.txt")) != "new\n" {
		t.Fatal("the undo of the undo did not bring the turn back")
	}
}

func TestTurnUndoRollBackAcrossTurns(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "one\n")
	c1 := e.capture(t, base)
	write(t, filepath.Join(e.repo, "f.txt"), "two\n")
	write(t, filepath.Join(e.repo, "g.txt"), "g\n")
	c2 := e.capture(t, c1.Base)
	p := e.plan(t, []string{c1.Record, c2.Record}, nil)
	if len(p.Files) != 2 || p.Files[0].Path != "f.txt" || p.Files[0].Want != rawGit(t, e.repo, "rev-parse", "HEAD:f.txt") {
		t.Fatalf("plan %+v", p.Files)
	}
	e.apply(t, p)
	if readFile(t, filepath.Join(e.repo, "f.txt")) != "a\nb\nc\n" || exists(filepath.Join(e.repo, "g.txt")) {
		t.Fatal("roll back did not reach before the first turn")
	}
	if p := e.plan(t, []string{c2.Record}, nil); len(p.Changed) != 2 {
		t.Fatalf("undoing the later turn after the roll back: changed %v", p.Changed)
	}
}

func TestTurnUndoRefusesWhenAFileChangedSince(t *testing.T) {
	e := newTurnEnv(t)
	c := agentTurn(t, e)
	write(t, filepath.Join(e.repo, "f.txt"), "edited after the turn\n")
	p := e.plan(t, []string{c.Record}, nil)
	if strings.Join(p.Changed, ",") != "f.txt" {
		t.Fatalf("changed = %v", p.Changed)
	}
	if _, err := e.ts.ApplyUndo(ctx, p); !errors.Is(err, ErrTurnUndoChanged) {
		t.Fatalf("apply: %v", err)
	}
	if readFile(t, filepath.Join(e.repo, "f.txt")) != "edited after the turn\n" || exists(filepath.Join(e.repo, "k.txt")) || !exists(filepath.Join(e.repo, "n.txt")) {
		t.Fatal("a refused undo touched the folder")
	}
	write(t, filepath.Join(e.repo, "f.txt"), "agent\n")
	write(t, filepath.Join(e.repo, "k.txt"), "recreated by someone\n")
	if p := e.plan(t, []string{c.Record}, nil); strings.Join(p.Changed, ",") != "k.txt" {
		t.Fatalf("a file back where the turn deleted it: changed %v", p.Changed)
	}
	if err := os.Remove(filepath.Join(e.repo, "k.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(e.repo, "f.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p := e.plan(t, []string{c.Record}, nil); strings.Join(p.Changed, ",") != "f.txt" {
		t.Fatalf("exec bit set since the turn: changed %v", p.Changed)
	}
}

func TestTurnUndoNeverWritesThroughALinkedFolder(t *testing.T) {
	e := newTurnEnv(t)
	write(t, filepath.Join(e.repo, "d", "x.txt"), "x\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "d")
	base := e.baseline(t)
	if err := os.RemoveAll(filepath.Join(e.repo, "d")); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(e.repo, "d")); err != nil {
		t.Fatal(err)
	}
	p := e.plan(t, []string{c.Record}, nil)
	if strings.Join(p.Changed, ",") != "d/x.txt" {
		t.Fatalf("changed = %v", p.Changed)
	}
	if exists(filepath.Join(outside, "x.txt")) {
		t.Fatal("wrote outside the folder")
	}
}

func TestTurnUndoRefusals(t *testing.T) {
	e := newTurnEnv(t)
	c := agentTurn(t, e)
	if _, err := e.ts.PlanUndo(ctx, e.repo, []string{strings.Repeat("0", len(c.Record))}, nil); !errors.Is(err, ErrTurnSnapshotMissing) {
		t.Fatalf("missing record: %v", err)
	}
	p := e.plan(t, []string{c.Record}, []TurnLeftOut{{Path: "secret.env", Reason: "looks like a secret"}, {Path: "f.txt", Reason: "submodule"}})
	if len(p.Refused) != 2 || p.Refused[0].Path != "f.txt" || !strings.Contains(p.Refused[0].Reason, "not captured") {
		t.Fatalf("refused %+v", p.Refused)
	}
	for _, f := range p.Files {
		if f.Path == "f.txt" {
			t.Fatal("a path the turn did not capture is in the plan")
		}
	}
	e.apply(t, p)
	if readFile(t, filepath.Join(e.repo, "f.txt")) != "agent\n" {
		t.Fatal("a refused path was changed")
	}

	e2 := newTurnEnv(t)
	c2 := agentTurn(t, e2)
	want := rawGit(t, e2.repo, "rev-parse", "HEAD:f.txt")
	loose := filepath.Join(e2.ts.dir, "objects", want[:2], want[2:])
	if err := os.Remove(loose); err != nil {
		t.Fatal(err)
	}
	if _, err := e2.ts.PlanUndo(ctx, e2.repo, []string{c2.Record}, nil); !errors.Is(err, ErrTurnUndoBlobsGone) {
		t.Fatalf("missing blob: %v", err)
	}

	e3 := newTurnEnv(t)
	c3 := agentTurn(t, e3)
	rawGit(t, e3.repo, "config", "core.sparseCheckout", "true")
	if _, err := e3.ts.PlanUndo(ctx, e3.repo, []string{c3.Record}, nil); !errors.Is(err, ErrTurnsSparse) {
		t.Fatalf("sparse: %v", err)
	}
}

func TestTurnUndoRefusesSubmodulesAndFilteredPaths(t *testing.T) {
	e := newTurnEnv(t)
	sub := filepath.Join(e.repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, sub, "init", "-q", "-b", "main")
	rawGit(t, sub, "config", "user.name", "T")
	rawGit(t, sub, "config", "user.email", "t@example.com")
	commitIn(t, sub, "s.txt", "one\n")
	write(t, filepath.Join(e.repo, "gone.bin"), "pointer\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "sub and bin")
	base := e.baseline(t)
	commitIn(t, sub, "s.txt", "two\n")
	if err := os.Remove(filepath.Join(e.repo, "gone.bin")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.repo, "f.txt"), "agent\n")
	c := e.capture(t, base)
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.bin filter=lfs\n")
	p := e.plan(t, []string{c.Record}, c.LeftOut)
	why := map[string]string{}
	for _, r := range p.Refused {
		why[r.Path] = r.Reason
	}
	if !strings.Contains(why["sub"], "submodule") || !strings.Contains(why["gone.bin"], "lfs") || len(p.Files) != 1 || p.Files[0].Path != "f.txt" {
		t.Fatalf("refused %+v files %+v", p.Refused, p.Files)
	}
	e.apply(t, p)
	if exists(filepath.Join(e.repo, "gone.bin")) || readFile(t, filepath.Join(sub, "s.txt")) != "two\n" {
		t.Fatal("a refused path was touched")
	}
	if readFile(t, filepath.Join(e.repo, "f.txt")) != "a\nb\nc\n" {
		t.Fatal("the plain file was not undone")
	}
}

func TestTurnUndoCRLFRoundTrip(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "config", "core.autocrlf", "true")
	write(t, filepath.Join(e.repo, "f.txt"), "a\r\nb\r\nc\r\n")
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.crlf text eol=crlf\n")
	write(t, filepath.Join(e.repo, "w.crlf"), "x\r\ny\r\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "crlf")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "agent\r\n")
	write(t, filepath.Join(e.repo, "w.crlf"), "z\r\n")
	c := e.capture(t, base)
	p := e.plan(t, []string{c.Record}, nil)
	if len(p.Changed) != 0 || len(p.Files) != 2 {
		t.Fatalf("plan %+v changed %v", p.Files, p.Changed)
	}
	res := e.apply(t, p)
	if got := readFile(t, filepath.Join(e.repo, "f.txt")); got != "a\r\nb\r\nc\r\n" {
		t.Fatalf("autocrlf file = %q", got)
	}
	if got := readFile(t, filepath.Join(e.repo, "w.crlf")); got != "x\r\ny\r\n" {
		t.Fatalf("eol=crlf file = %q", got)
	}
	if len(res.Displaced) != 0 {
		t.Fatalf("CRLF bytes a checkout writes counted as displaced: %+v", res.Displaced)
	}
	if got := rawGit(t, e.repo, "status", "--porcelain"); got != "" {
		t.Fatalf("status = %q", got)
	}
}

func TestTurnUndoKeepsDisplacedBytes(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "config", "core.autocrlf", "input")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "x\r\ny\r\n")
	c := e.capture(t, base)
	p := e.plan(t, []string{c.Record}, nil)
	if len(p.Changed) != 0 {
		t.Fatalf("changed %v", p.Changed)
	}
	res := e.apply(t, p)
	if len(res.Displaced) != 1 || res.Displaced[0].Path != "f.txt" {
		t.Fatalf("displaced %+v", res.Displaced)
	}
	r, err := e.ts.session().runIO(ctx, e.ts.env(), nil, nil, "cat-file", "-p", res.Displaced[0].After)
	if err != nil || r.code != 0 || string(r.out) != "x\r\ny\r\n" {
		t.Fatalf("the store does not hold the displaced bytes: %v %q", err, r.out)
	}
	u := e.capture(t, c.Base)
	rec, err := e.ts.RecordWithDisplaced(ctx, u.Record, res.Displaced)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.side(t, rec, "displaced", "f.txt"); got != "x\r\ny\r\n" {
		t.Fatalf("record's displaced copy = %q", got)
	}
	if d, err := e.ts.DiffTurn(ctx, rec, 0); err != nil || !strings.Contains(d.Text, "f.txt") {
		t.Fatalf("diff of the record with displaced bytes: %v", err)
	}
	if err := e.ts.UpdateTurnRef(ctx, TurnRefName(e.repo, 1), rec); err != nil {
		t.Fatal(err)
	}
	if err := e.ts.GC(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.side(t, rec, "displaced", "f.txt"); got != "x\r\ny\r\n" {
		t.Fatalf("after gc: %q", got)
	}
}

func raceTurn(t *testing.T, e *turnEnv) *TurnUndoPlan {
	t.Helper()
	c := agentTurn(t, e)
	p := e.plan(t, []string{c.Record}, nil)
	if len(p.Changed) != 0 {
		t.Fatalf("changed %v", p.Changed)
	}
	return p
}

func TestTurnUndoRacesKeepTheNewEdit(t *testing.T) {
	defer func() { turnUndoStep = nil }()
	cases := []struct {
		name, path, step string
		race             func(t *testing.T, full string)
		want             string
		aside            bool
	}{
		{"replace: edit before the move aside", "f.txt", "temp", func(t *testing.T, full string) { write(t, full, "newer edit\n") }, "newer edit\n", false},
		{"replace: new file after the move aside", "f.txt", "aside", func(t *testing.T, full string) { write(t, full, "newer edit\n") }, "newer edit\n", true},
		{"replace: edit between hash and rename", "f.txt", "hashed", func(t *testing.T, full string) { write(t, full, "newer edit\n") }, "newer edit\n", true},
		{"delete: edit before the move aside", "n.txt", "start", func(t *testing.T, full string) { write(t, full, "newer edit\n") }, "newer edit\n", false},
		{"delete: deleted and recreated after the move aside", "n.txt", "aside", func(t *testing.T, full string) { write(t, full, "newer edit\n") }, "newer edit\n", true},
		{"recreate: made before the rename", "k.txt", "temp", func(t *testing.T, full string) { write(t, full, "newer edit\n") }, "newer edit\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newTurnEnv(t)
			p := raceTurn(t, e)
			full := filepath.Join(e.repo, tc.path)
			turnUndoStep = func(step, path string) error {
				if step == tc.step && path == tc.path {
					tc.race(t, full)
				}
				return nil
			}
			res := e.apply(t, p)
			turnUndoStep = nil
			if res.Stopped != tc.path || res.Why == "" {
				t.Fatalf("result %+v", res)
			}
			if got := readFile(t, full); got != tc.want {
				t.Fatalf("%s = %q: the new edit was lost", tc.path, got)
			}
			if tc.aside != (len(res.KeptAside) == 1) {
				t.Fatalf("kept aside %v", res.KeptAside)
			}
			left := undoLeftovers(t, e.repo)
			if len(left) != len(res.KeptAside) {
				t.Fatalf("left in the folder %v, named %v", left, res.KeptAside)
			}
			for _, k := range res.KeptAside {
				if !strings.HasSuffix(k, ".old") || !exists(filepath.Join(e.repo, k)) {
					t.Fatalf("kept aside %q is not there", k)
				}
			}
			if j := journals(t, e); len(j) != 0 {
				t.Fatalf("journal left after a reported stop: %v", j)
			}
		})
	}
}

func TestTurnUndoJournalRecoveryAfterACrashAtEachStep(t *testing.T) {
	defer func() { turnUndoStep = nil }()
	crash := errors.New("crash")
	type want struct{ f, k, n string }
	agentSide := want{"agent\n", "", "new\n"}
	cases := []struct {
		path, step string
		want       want
		kept       bool
	}{
		{"", "journal", agentSide, false},
		{"f.txt", "start", agentSide, false},
		{"f.txt", "temp", agentSide, false},
		{"f.txt", "aside", agentSide, false},
		{"f.txt", "hashed", agentSide, false},
		{"f.txt", "placed", want{"a\nb\nc\n", "", "new\n"}, true},
		{"f.txt", "stored", want{"a\nb\nc\n", "", "new\n"}, true},
		{"k.txt", "temp", want{"a\nb\nc\n", "", "new\n"}, false},
		{"k.txt", "placed", want{"a\nb\nc\n", "keep\n", "new\n"}, false},
		{"n.txt", "aside", want{"a\nb\nc\n", "keep\n", "new\n"}, false},
		{"n.txt", "hashed", want{"a\nb\nc\n", "keep\n", "new\n"}, false},
		{"n.txt", "stored", want{"a\nb\nc\n", "keep\n", "new\n"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.path+" "+tc.step, func(t *testing.T) {
			e := newTurnEnv(t)
			p := raceTurn(t, e)
			turnUndoStep = func(step, path string) error {
				if step == tc.step && path == tc.path {
					return crash
				}
				return nil
			}
			if _, err := e.ts.ApplyUndo(ctx, p); !errors.Is(err, crash) {
				t.Fatalf("apply: %v", err)
			}
			turnUndoStep = nil
			js := journals(t, e)
			if len(js) != 1 {
				t.Fatalf("journals %v", js)
			}
			line, err := RecoverTurnUndo(js[0])
			if err != nil {
				t.Fatal(err)
			}
			read := func(name string) string {
				b, err := os.ReadFile(filepath.Join(e.repo, name))
				if err != nil {
					return ""
				}
				return string(b)
			}
			if got := (want{read("f.txt"), read("k.txt"), read("n.txt")}); got != tc.want {
				t.Fatalf("after recovery %+v, want %+v (%s)", got, tc.want, line)
			}
			left := undoLeftovers(t, e.repo)
			if tc.kept != (len(left) == 1) || tc.kept && (!strings.HasSuffix(left[0], ".old") || !strings.Contains(line, left[0])) {
				t.Fatalf("left %v, line %q", left, line)
			}
			if len(journals(t, e)) != 0 {
				t.Fatal("the journal stayed after recovery")
			}
		})
	}
}

func TestTurnUndoRecoveryRefusesAForeignJournal(t *testing.T) {
	e := newTurnEnv(t)
	dir := e.ts.UndoJournalDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	j := filepath.Join(dir, "undo-x.json")
	victim := filepath.Join(t.TempDir(), "victim")
	write(t, victim, "keep me\n")
	body := `{"version":1,"id":"x","root":"` + e.repo + `","files":[{"path":"../victim","temp":"` + victim + `","displaced":"` + victim + `"}]}`
	write(t, j, body)
	if _, err := RecoverTurnUndo(j); !errors.Is(err, ErrTurnUndoBadJournal) {
		t.Fatalf("foreign journal: %v", err)
	}
	if readFile(t, victim) != "keep me\n" {
		t.Fatal("recovery touched a file outside the folder")
	}
}

func TestTurnUndoKeepsToItsFolderWhenAFolderIsSwappedForALink(t *testing.T) {
	defer func() { turnUndoStep = nil }()
	for _, step := range []string{"temp", "aside", "hashed"} {
		t.Run(step, func(t *testing.T) {
			e := newTurnEnv(t)
			write(t, filepath.Join(e.repo, "d", "x.txt"), "x\n")
			rawGit(t, e.repo, "add", "-A")
			rawGit(t, e.repo, "commit", "-q", "-m", "d")
			base := e.baseline(t)
			write(t, filepath.Join(e.repo, "d", "x.txt"), "agent\n")
			c := e.capture(t, base)
			p := e.plan(t, []string{c.Record}, nil)
			outside := t.TempDir()
			write(t, filepath.Join(outside, "x.txt"), "agent\n")
			turnUndoStep = func(s, path string) error {
				if s == step && path == "d/x.txt" {
					if err := os.Rename(filepath.Join(e.repo, "d"), filepath.Join(e.repo, "d-moved")); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(outside, filepath.Join(e.repo, "d")); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			}
			res, err := e.ts.ApplyUndo(ctx, p)
			turnUndoStep = nil
			if err != nil {
				t.Fatal(err)
			}
			entries, rerr := os.ReadDir(outside)
			if rerr != nil {
				t.Fatal(rerr)
			}
			if len(entries) != 1 || readFile(t, filepath.Join(outside, "x.txt")) != "agent\n" {
				t.Fatalf("the undo reached outside the folder through the link: %v, result %+v", entries, res)
			}
			if got := readFile(t, filepath.Join(e.repo, "d-moved", "x.txt")); got != "x\n" && got != "agent\n" {
				t.Fatalf("the moved folder holds %q", got)
			}
		})
	}
}

func TestTurnUndoRecoveryNamesTheFilesAlreadyUndone(t *testing.T) {
	defer func() { turnUndoStep = nil }()
	crash := errors.New("crash")
	e := newTurnEnv(t)
	p := raceTurn(t, e)
	turnUndoStep = func(step, path string) error {
		if step == "temp" && path == "k.txt" {
			return crash
		}
		return nil
	}
	if _, err := e.ts.ApplyUndo(ctx, p); !errors.Is(err, crash) {
		t.Fatalf("apply: %v", err)
	}
	turnUndoStep = nil
	js := journals(t, e)
	if len(js) != 1 {
		t.Fatalf("journals %v", js)
	}
	line, err := RecoverTurnUndo(js[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, "already undone before it stopped: f.txt") || strings.Contains(line, "k.txt") {
		t.Fatalf("line %q", line)
	}
	if left, _ := filepath.Glob(filepath.Join(e.ts.UndoJournalDir(), "undo-*")); len(left) != 0 {
		t.Fatalf("left beside the journal: %v", left)
	}
}

func TestTurnUndoRecoveryKeepsTheJournalWhenAFolderCanNotBeLookedIn(t *testing.T) {
	defer func() { turnUndoStep = nil }()
	crash := errors.New("crash")
	e := newTurnEnv(t)
	write(t, filepath.Join(e.repo, "d", "x.txt"), "x\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "d")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "d", "x.txt"), "agent\n")
	c := e.capture(t, base)
	p := e.plan(t, []string{c.Record}, nil)
	turnUndoStep = func(step, path string) error {
		if step == "aside" && path == "d/x.txt" {
			return crash
		}
		return nil
	}
	if _, err := e.ts.ApplyUndo(ctx, p); !errors.Is(err, crash) {
		t.Fatalf("apply: %v", err)
	}
	turnUndoStep = nil
	if err := os.Rename(filepath.Join(e.repo, "d"), filepath.Join(e.repo, "d-real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(e.repo, "d-real"), filepath.Join(e.repo, "d")); err != nil {
		t.Fatal(err)
	}
	js := journals(t, e)
	if len(js) != 1 {
		t.Fatalf("journals %v", js)
	}
	line, err := RecoverTurnUndo(js[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(line, "nothing was left half done") || !strings.Contains(line, "could not look in d") || !strings.Contains(line, "stays") {
		t.Fatalf("line %q", line)
	}
	if !exists(js[0]) {
		t.Fatal("the journal was deleted while a copy may still be kept aside")
	}
	if l := undoLeftovers(t, filepath.Join(e.repo, "d-real")); len(l) != 2 {
		t.Fatalf("the moved-aside copy: %v", l)
	}
	if err := os.Remove(filepath.Join(e.repo, "d")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.repo, "d-real"), filepath.Join(e.repo, "d")); err != nil {
		t.Fatal(err)
	}
	line, err = RecoverTurnUndo(js[0])
	if err != nil || !strings.Contains(line, "put back as they were: d/x.txt") || exists(js[0]) {
		t.Fatalf("second start: %q %v", line, err)
	}
	if readFile(t, filepath.Join(e.repo, "d", "x.txt")) != "agent\n" || len(undoLeftovers(t, e.repo)) != 0 {
		t.Fatal("the copy was not put back, or a temporary file stayed")
	}
}
