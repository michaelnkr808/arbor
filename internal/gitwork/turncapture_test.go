package gitwork

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type turnEnv struct {
	*env
	ts *TurnStore
}

func newTurnEnv(t *testing.T) *turnEnv {
	t.Helper()
	e := newEnv(t)
	ts, err := e.g.OpenTurnStore(ctx, "r1", e.repo)
	if err != nil {
		t.Fatal(err)
	}
	return &turnEnv{env: e, ts: ts}
}

func (e *turnEnv) capture(t *testing.T, prev string) *TurnCapture {
	t.Helper()
	c, err := e.ts.Capture(ctx, e.repo, prev)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *turnEnv) baseline(t *testing.T) string {
	t.Helper()
	c := e.capture(t, "")
	if c.Record != "" || len(c.Changes) != 0 {
		t.Fatalf("baseline made a record: %+v", c)
	}
	return c.Base
}

// side reads <record>:<side>/<path> from the store with no alternates.
func (e *turnEnv) side(t *testing.T, record, side, path string) (string, bool) {
	t.Helper()
	r, err := e.ts.session().runIO(ctx, e.ts.env(), nil, nil, "cat-file", "-p", record+":"+side+"/"+path)
	if err != nil {
		t.Fatal(err)
	}
	if r.code != 0 {
		return "", false
	}
	return string(r.out), true
}

func changeOf(c *TurnCapture, path string) (TurnChange, bool) {
	for _, ch := range c.Changes {
		if ch.Path == path {
			return ch, true
		}
	}
	return TurnChange{}, false
}

func leftOutReason(c *TurnCapture, path string) string {
	for _, l := range c.LeftOut {
		if l.Path == path {
			return l.Reason
		}
	}
	return ""
}

func changedPaths(c *TurnCapture) string {
	var ps []string
	for _, ch := range c.Changes {
		ps = append(ps, ch.Path)
	}
	return strings.Join(ps, ",")
}

// gitDirDigest is every file under the repository's .git with a hash of its
// bytes, and every folder: index, HEAD, refs, objects and packs.
func gitDirDigest(t *testing.T, repo string) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join(repo, ".git")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			out[rel] = "dir"
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameDigest(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	for p, h := range a {
		if b[p] != h {
			t.Errorf("%s: .git/%s changed or went away", what, p)
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			t.Errorf("%s: .git/%s appeared", what, p)
		}
	}
}

func TestTurnCaptureLeavesGitDirByteIdentical(t *testing.T) {
	e := newTurnEnv(t)
	write(t, filepath.Join(e.repo, "staged.txt"), "staged\n")
	rawGit(t, e.repo, "add", "staged.txt")
	rawGit(t, e.repo, "gc", "-q")
	before := gitDirDigest(t, e.repo)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "a\nB\nc\n")
	write(t, filepath.Join(e.repo, "new.txt"), "new\n")
	write(t, filepath.Join(e.repo, ".env"), "TOKEN=x\n")
	write(t, filepath.Join(e.repo, "ignored", "x"), "ignored\n")
	if err := os.Remove(filepath.Join(e.repo, "k.txt")); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	if got := changedPaths(c); got != "f.txt,k.txt,new.txt" {
		t.Fatalf("changes = %q", got)
	}
	if _, err := e.ts.DiffTurn(ctx, c.Record, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.ts.DiffTurnStat(ctx, c.Record); err != nil {
		t.Fatal(err)
	}
	if err := e.ts.UpdateTurnRef(ctx, TurnRefName(e.repo, 1), c.Record); err != nil {
		t.Fatal(err)
	}
	if err := e.ts.GC(ctx); err != nil {
		t.Fatal(err)
	}
	sameDigest(t, "capture", before, gitDirDigest(t, e.repo))
	tmp, _ := os.ReadDir(filepath.Join(e.home, "tmp"))
	if len(tmp) != 0 {
		t.Fatalf("temporary index folders left behind: %d", len(tmp))
	}
}

func TestTurnCaptureInALinkedWorktree(t *testing.T) {
	e := newTurnEnv(t)
	wt := e.agent(t, "a1")
	before := gitDirDigest(t, e.repo)
	c0, err := e.ts.Capture(ctx, wt, "")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(wt, "f.txt"), "in the worktree\n")
	c, err := e.ts.Capture(ctx, wt, c0.Base)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.side(t, c.Record, "after", "f.txt"); got != "in the worktree\n" {
		t.Fatalf("after = %q", got)
	}
	if TurnRefName(wt, 1) == TurnRefName(e.repo, 1) {
		t.Fatal("two work trees share a ref name")
	}
	sameDigest(t, "worktree capture", before, gitDirDigest(t, e.repo))
}

func TestTurnCaptureModify(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "a\nB\nc\n")
	c := e.capture(t, base)
	ch, ok := changeOf(c, "f.txt")
	if !ok || len(c.Changes) != 1 || ch.Before == "" || ch.After == "" || ch.BeforeMode != "100644" || ch.AfterMode != "100644" {
		t.Fatalf("changes = %+v", c.Changes)
	}
	if got, _ := e.side(t, c.Record, "before", "f.txt"); got != "a\nb\nc\n" {
		t.Fatalf("before = %q", got)
	}
	if got, _ := e.side(t, c.Record, "after", "f.txt"); got != "a\nB\nc\n" {
		t.Fatalf("after = %q", got)
	}
	write(t, filepath.Join(e.repo, "f.txt"), "a\nB\nC\n")
	c2 := e.capture(t, c.Base)
	if got, _ := e.side(t, c2.Record, "before", "f.txt"); got != "a\nB\nc\n" {
		t.Fatalf("second turn starts at %q, want the end of the first", got)
	}
	if c3 := e.capture(t, c2.Base); len(c3.Changes) != 0 || c3.Base != c2.Base || c3.Record == "" {
		t.Fatalf("a turn with no change = %+v", c3)
	}
}

func TestTurnCaptureDelete(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	if err := os.Remove(filepath.Join(e.repo, "k.txt")); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	ch, ok := changeOf(c, "k.txt")
	if !ok || ch.After != "" || ch.AfterMode != "" || ch.Before == "" {
		t.Fatalf("changes = %+v", c.Changes)
	}
	if _, ok := e.side(t, c.Record, "after", "k.txt"); ok {
		t.Fatal("deleted file has an after side")
	}
	if got, _ := e.side(t, c.Record, "before", "k.txt"); got != "keep\n" {
		t.Fatalf("before = %q", got)
	}
}

func TestTurnCaptureAdd(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "dir", "new.txt"), "brand new\n")
	c := e.capture(t, base)
	ch, ok := changeOf(c, "dir/new.txt")
	if !ok || ch.Before != "" || ch.AfterMode != "100644" {
		t.Fatalf("changes = %+v", c.Changes)
	}
	if got, _ := e.side(t, c.Record, "after", "dir/new.txt"); got != "brand new\n" {
		t.Fatalf("after = %q", got)
	}
	if out := rawGit(t, e.repo, "status", "--porcelain"); out != "?? dir/" {
		t.Fatalf("the capture changed the index: status %q", out)
	}
}

func TestTurnCaptureStagedOnlyShowsNothing(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "staged only\n")
	rawGit(t, e.repo, "add", "f.txt")
	write(t, filepath.Join(e.repo, "f.txt"), "a\nb\nc\n")
	c := e.capture(t, base)
	if len(c.Changes) != 0 || c.Base != base {
		t.Fatalf("a staged-only edit showed up: %+v", c.Changes)
	}
}

func TestTurnCaptureIntentToAddBecomesABlob(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "ita.txt"), "intent\n")
	rawGit(t, e.repo, "add", "-N", "ita.txt")
	c := e.capture(t, base)
	if got, ok := e.side(t, c.Record, "after", "ita.txt"); !ok || got != "intent\n" {
		t.Fatalf("intent-to-add file = %q %v; changes %+v", got, ok, c.Changes)
	}
	c2 := e.capture(t, "")
	write(t, filepath.Join(e.repo, "ita.txt"), "intent 2\n")
	c3 := e.capture(t, c2.Base)
	if got, _ := e.side(t, c3.Record, "before", "ita.txt"); got != "intent\n" {
		t.Fatalf("a baseline from an index with an intent-to-add entry: before = %q, changes %+v", got, c3.Changes)
	}
}

func TestTurnCaptureRenameIsDeleteAndAdd(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	if err := os.Rename(filepath.Join(e.repo, "k.txt"), filepath.Join(e.repo, "moved.txt")); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	del, ok1 := changeOf(c, "k.txt")
	add, ok2 := changeOf(c, "moved.txt")
	if !ok1 || !ok2 || del.After != "" || add.Before != "" || del.Before != add.After {
		t.Fatalf("changes = %+v", c.Changes)
	}
}

func TestTurnCaptureExecBit(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	if err := os.Chmod(filepath.Join(e.repo, "f.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	ch, ok := changeOf(c, "f.txt")
	if !ok || ch.BeforeMode != "100644" || ch.AfterMode != "100755" || ch.Before != ch.After {
		t.Fatalf("changes = %+v", c.Changes)
	}
	rawGit(t, e.repo, "config", "core.fileMode", "false")
	if err := os.Chmod(filepath.Join(e.repo, "k.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c2 := e.capture(t, c.Base); len(c2.Changes) != 0 {
		t.Fatalf("exec bit counted with core.fileMode=false: %+v", c2.Changes)
	}
}

func TestTurnCaptureSymlink(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	if err := os.Symlink("f.txt", filepath.Join(e.repo, "link")); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	ch, ok := changeOf(c, "link")
	if !ok || ch.AfterMode != "120000" {
		t.Fatalf("changes = %+v", c.Changes)
	}
	if got, _ := e.side(t, c.Record, "after", "link"); got != "f.txt" {
		t.Fatalf("link blob = %q", got)
	}
}

func TestTurnCaptureTypeChange(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	p := filepath.Join(e.repo, "k.txt")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("f.txt", p); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	ch, ok := changeOf(c, "k.txt")
	if !ok || ch.BeforeMode != "100644" || ch.AfterMode != "120000" {
		t.Fatalf("file to symlink: changes = %+v", c.Changes)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p, "inside.txt"), "now a folder\n")
	c2 := e.capture(t, c.Base)
	old, ok1 := changeOf(c2, "k.txt")
	inner, ok2 := changeOf(c2, "k.txt/inside.txt")
	if !ok1 || !ok2 || old.AfterMode != "" || old.BeforeMode != "120000" || inner.AfterMode != "100644" {
		t.Fatalf("symlink to folder: changes = %+v left out %+v", c2.Changes, c2.LeftOut)
	}
}

func TestTurnCaptureLeavesOutSubmodule(t *testing.T) {
	e := newTurnEnv(t)
	sub := filepath.Join(e.repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, sub, "init", "-q", "-b", "main")
	rawGit(t, sub, "config", "user.name", "T")
	rawGit(t, sub, "config", "user.email", "t@example.com")
	commitIn(t, sub, "s.txt", "one\n")
	rawGit(t, e.repo, "add", "sub")
	rawGit(t, e.repo, "commit", "-q", "-m", "add sub")
	base := e.baseline(t)
	commitIn(t, sub, "s.txt", "two\n")
	c := e.capture(t, base)
	if len(c.Changes) != 0 || leftOutReason(c, "sub") != "submodule" {
		t.Fatalf("changes %+v left out %+v", c.Changes, c.LeftOut)
	}
	if c.Base != base {
		t.Fatal("the submodule entry moved in the base tree")
	}
}

func TestTurnCaptureCRLF(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "config", "core.autocrlf", "true")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "win.txt"), "one\r\ntwo\r\n")
	c := e.capture(t, base)
	if got, _ := e.side(t, c.Record, "after", "win.txt"); got != "one\ntwo\n" {
		t.Fatalf("autocrlf: blob = %q", got)
	}
	rawGit(t, e.repo, "config", "core.autocrlf", "false")
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.crlf text eol=crlf\n")
	write(t, filepath.Join(e.repo, "a.crlf"), "x\r\ny\r\n")
	c2 := e.capture(t, c.Base)
	if got, _ := e.side(t, c2.Record, "after", "a.crlf"); got != "x\ny\n" {
		t.Fatalf(".gitattributes eol=crlf: blob = %q", got)
	}
}

func TestTurnCaptureLeavesOutFilteredPaths(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "config", "filter.lfs.clean", "touch "+filepath.Join(e.home, "ran"))
	rawGit(t, e.repo, "config", "filter.lfs.required", "true")
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.bin filter=lfs diff=lfs merge=lfs -text\n")
	rawGit(t, e.repo, "add", ".gitattributes")
	rawGit(t, e.repo, "commit", "-q", "-m", "lfs")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "big.bin"), "binary\n")
	write(t, filepath.Join(e.repo, "f.txt"), "plain\n")
	c := e.capture(t, base)
	if r := leftOutReason(c, "big.bin"); !strings.Contains(r, "lfs") {
		t.Fatalf("big.bin left out as %q; changes %+v", r, c.Changes)
	}
	if got := changedPaths(c); got != "f.txt" {
		t.Fatalf("changes = %q", got)
	}
	if _, err := os.Stat(filepath.Join(e.home, "ran")); err == nil {
		t.Fatal("the filter program ran")
	}
}

func TestTurnCaptureRecordsDeletionOfAFilteredFile(t *testing.T) {
	e := newTurnEnv(t)
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.bin filter=lfs diff=lfs merge=lfs -text\n")
	write(t, filepath.Join(e.repo, "gone.bin"), "pointer gone\n")
	write(t, filepath.Join(e.repo, "kept.bin"), "pointer kept\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "lfs files")
	base := e.baseline(t)
	if err := os.Remove(filepath.Join(e.repo, "gone.bin")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.repo, "kept.bin"), "pointer edited\n")
	c := e.capture(t, base)
	ch, ok := changeOf(c, "gone.bin")
	if !ok || ch.After != "" || ch.Before != rawGit(t, e.repo, "rev-parse", "HEAD:gone.bin") {
		t.Fatalf("deletion of a filtered file: changes %+v left out %+v", c.Changes, c.LeftOut)
	}
	if got, _ := e.side(t, c.Record, "before", "gone.bin"); got != "pointer gone\n" {
		t.Fatalf("before = %q", got)
	}
	if _, ok := changeOf(c, "kept.bin"); ok || !strings.Contains(leftOutReason(c, "kept.bin"), "lfs") {
		t.Fatalf("content change of a filtered file: changes %+v left out %+v", c.Changes, c.LeftOut)
	}
	if c.Incomplete != 0 {
		t.Fatalf("incomplete = %d", c.Incomplete)
	}
}

func TestTurnCaptureSeesAssumeUnchangedFiles(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "update-index", "--assume-unchanged", "k.txt")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "k.txt"), "edited behind the bit\n")
	c := e.capture(t, base)
	if got, _ := e.side(t, c.Record, "after", "k.txt"); got != "edited behind the bit\n" {
		t.Fatalf("edit to an assume-unchanged file missed: changes %+v left out %+v", c.Changes, c.LeftOut)
	}
	write(t, filepath.Join(e.repo, "k.txt"), "edited again\n")
	c2 := e.capture(t, "")
	write(t, filepath.Join(e.repo, "k.txt"), "and again\n")
	c3 := e.capture(t, c2.Base)
	if got, _ := e.side(t, c3.Record, "before", "k.txt"); got != "edited again\n" {
		t.Fatalf("baseline kept the stale assume-unchanged entry: before = %q", got)
	}
}

func TestTurnCaptureNewFileRulesFollowHEAD(t *testing.T) {
	e := newTurnEnv(t)
	old := turnUntrackedMax
	turnUntrackedMax = 8
	defer func() { turnUntrackedMax = old }()
	write(t, filepath.Join(e.repo, "grow.txt"), "tiny\n")
	write(t, filepath.Join(e.repo, "staged.env"), "TOKEN=one\n")
	rawGit(t, e.repo, "add", "staged.env")
	write(t, filepath.Join(e.repo, "ita.pem"), "key one\n")
	rawGit(t, e.repo, "add", "-N", "ita.pem")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "f\n")
	c1 := e.capture(t, base)
	if _, ok := changeOf(c1, "grow.txt"); ok {
		t.Fatalf("grow.txt captured as a turn change at baseline: %+v", c1.Changes)
	}
	write(t, filepath.Join(e.repo, "grow.txt"), "now bigger than eight bytes\n")
	write(t, filepath.Join(e.repo, "staged.env"), "TOKEN=two\n")
	write(t, filepath.Join(e.repo, "ita.pem"), "key two\n")
	c := e.capture(t, c1.Base)
	if r := leftOutReason(c, "grow.txt"); !strings.Contains(r, "new file bigger") {
		t.Fatalf("a new file over the limit counted as tracked: reason %q changes %+v", r, c.Changes)
	}
	for _, p := range []string{"staged.env", "ita.pem"} {
		if _, ok := changeOf(c, p); ok || leftOutReason(c, p) != "looks like a secret" {
			t.Fatalf("%s: changes %+v left out %+v", p, c.Changes, c.LeftOut)
		}
	}
	for _, rec := range []string{c1.Record, c.Record} {
		for _, side := range []string{"before", "after"} {
			for _, p := range []string{"staged.env", "ita.pem"} {
				if _, ok := e.side(t, rec, side, p); ok {
					t.Fatalf("%s entered the store", p)
				}
			}
		}
	}
	commitIn(t, e.repo, "grow.txt", "committed now, still small\n")
	c2 := e.capture(t, "")
	write(t, filepath.Join(e.repo, "grow.txt"), "a committed file may grow past the new-file limit\n")
	if got := changedPaths(e.capture(t, c2.Base)); got != "grow.txt" {
		t.Fatalf("a file in HEAD got the new-file limit: %q", got)
	}
}

func TestTurnCaptureFilesCommittedDuringATurnAreStillNew(t *testing.T) {
	e := newTurnEnv(t)
	old := turnUntrackedMax
	turnUntrackedMax = 8
	defer func() { turnUntrackedMax = old }()
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "prod.env"), "TOKEN=committed\n")
	write(t, filepath.Join(e.repo, "big.dat"), "bigger than eight bytes\n")
	write(t, filepath.Join(e.repo, "f.txt"), "ordinary edit\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "agent commit")
	c := e.capture(t, base)
	if r := leftOutReason(c, "prod.env"); r != "looks like a secret" {
		t.Fatalf("committed secret left out as %q; changes %+v", r, c.Changes)
	}
	if r := leftOutReason(c, "big.dat"); !strings.Contains(r, "new file bigger") {
		t.Fatalf("committed big new file left out as %q; changes %+v", r, c.Changes)
	}
	if got := changedPaths(c); got != "f.txt" {
		t.Fatalf("changes = %q", got)
	}
	if _, ok := e.side(t, c.Record, "after", "prod.env"); ok {
		t.Fatal("a committed secret entered the store")
	}
	write(t, filepath.Join(e.repo, "prod.env"), "TOKEN=again\n")
	c2 := e.capture(t, c.Base)
	if leftOutReason(c2, "prod.env") != "looks like a secret" {
		t.Fatalf("next turn: %+v %+v", c2.Changes, c2.LeftOut)
	}
}

func TestTurnCaptureForceAddedIgnoredFile(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "build.log"), "forced\n")
	rawGit(t, e.repo, "add", "-f", "build.log")
	c := e.capture(t, base)
	if got, _ := e.side(t, c.Record, "after", "build.log"); got != "forced\n" {
		t.Fatalf("force-added ignored file: changes %+v left out %+v", c.Changes, c.LeftOut)
	}
	write(t, filepath.Join(e.repo, "build.log"), "forced 2\n")
	c2 := e.capture(t, c.Base)
	if got, _ := e.side(t, c2.Record, "after", "build.log"); got != "forced 2\n" {
		t.Fatalf("edit of a force-added ignored file: %+v", c2.Changes)
	}
	if c.Incomplete != 0 || c2.Incomplete != 0 {
		t.Fatalf("incomplete %d %d", c.Incomplete, c2.Incomplete)
	}
}

func TestTurnCaptureLeavesOutUnreadableFile(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	p := filepath.Join(e.repo, "locked.txt")
	write(t, p, "no reading\n")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o644)
	if f, err := os.Open(p); err == nil {
		f.Close()
		t.Skip("running as a user who can read any file")
	}
	write(t, filepath.Join(e.repo, "f.txt"), "readable\n")
	c := e.capture(t, base)
	if r := leftOutReason(c, "locked.txt"); !strings.Contains(r, "could not be read") {
		t.Fatalf("unreadable file left out as %q", r)
	}
	if got := changedPaths(c); got != "f.txt" {
		t.Fatalf("changes = %q", got)
	}
}

func TestTurnCaptureAsksForABaselineWhenTheSourcePrunedABaseBlob(t *testing.T) {
	for _, how := range []string{"edited", "deleted"} {
		e := newTurnEnv(t)
		write(t, filepath.Join(e.repo, "s.txt"), "staged only once\n")
		rawGit(t, e.repo, "add", "s.txt")
		base := e.baseline(t)
		rawGit(t, e.repo, "rm", "-q", "--cached", "s.txt")
		switch how {
		case "edited":
			write(t, filepath.Join(e.repo, "s.txt"), "changed\n")
		case "deleted":
			if err := os.Remove(filepath.Join(e.repo, "s.txt")); err != nil {
				t.Fatal(err)
			}
		}
		rawGit(t, e.repo, "reflog", "expire", "--expire=now", "--all")
		rawGit(t, e.repo, "gc", "-q", "--prune=now")
		if _, err := e.ts.Capture(ctx, e.repo, base); !errors.Is(err, ErrTurnsBaseGone) {
			t.Fatalf("%s: base blob pruned by the source: %v", how, err)
		}
		fresh := e.baseline(t)
		write(t, filepath.Join(e.repo, "s.txt"), "back\n")
		if c := e.capture(t, fresh); !strings.Contains(changedPaths(c), "s.txt") {
			t.Fatalf("after a new baseline: %+v", c.Changes)
		}
	}
}

func TestTurnCaptureLeavesOutSecrets(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, ".env"), "TOKEN=x\n")
	write(t, filepath.Join(e.repo, "keys", "id_rsa"), "key\n")
	c := e.capture(t, base)
	if len(c.Changes) != 0 || leftOutReason(c, ".env") != "looks like a secret" || leftOutReason(c, "keys/id_rsa") != "looks like a secret" {
		t.Fatalf("changes %+v left out %+v", c.Changes, c.LeftOut)
	}
	if c.Incomplete != 0 {
		t.Fatalf("left-out files counted as moving: %d", c.Incomplete)
	}
}

func TestTurnCaptureLeavesOutBigFiles(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "huge.dat"), strings.Repeat("x", 5<<20+1))
	write(t, filepath.Join(e.repo, "small.dat"), "small\n")
	c := e.capture(t, base)
	if r := leftOutReason(c, "huge.dat"); !strings.Contains(r, "5 MB") {
		t.Fatalf("huge.dat left out as %q", r)
	}
	if got := changedPaths(c); got != "small.dat" {
		t.Fatalf("changes = %q", got)
	}
	old := turnTrackedMax
	turnTrackedMax = 4
	defer func() { turnTrackedMax = old }()
	write(t, filepath.Join(e.repo, "f.txt"), "longer than four\n")
	c2 := e.capture(t, c.Base)
	if r := leftOutReason(c2, "f.txt"); r == "" || len(c2.Changes) != 0 {
		t.Fatalf("big tracked file: changes %+v left out %+v", c2.Changes, c2.LeftOut)
	}
	if c2.Base != c.Base {
		t.Fatal("a left-out tracked file lost its previous entry")
	}
}

func TestTurnCaptureBudgets(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	old := turnBudgetBytes
	turnBudgetBytes = 10
	write(t, filepath.Join(e.repo, "f.txt"), "tracked1\n")
	write(t, filepath.Join(e.repo, "u.txt"), "untracked\n")
	c := e.capture(t, base)
	turnBudgetBytes = old
	if got := changedPaths(c); got != "f.txt" {
		t.Fatalf("size budget: changes = %q left out %+v", got, c.LeftOut)
	}
	if r := leftOutReason(c, "u.txt"); !strings.Contains(r, "size budget") {
		t.Fatalf("u.txt left out as %q", r)
	}
	oldTime := turnBudgetTime
	turnBudgetTime = 0
	defer func() { turnBudgetTime = oldTime }()
	write(t, filepath.Join(e.repo, "k.txt"), "changed\n")
	c2 := e.capture(t, c.Base)
	if len(c2.Changes) != 0 || !strings.Contains(leftOutReason(c2, "k.txt"), "time budget") {
		t.Fatalf("time budget: changes %+v left out %+v", c2.Changes, c2.LeftOut)
	}
}

func TestTurnCaptureLeavesOutNestedRepo(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	nested := filepath.Join(e.repo, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, nested, "init", "-q")
	write(t, filepath.Join(nested, "n.txt"), "inside\n")
	c := e.capture(t, base)
	if len(c.Changes) != 0 || leftOutReason(c, "nested") != "nested repository" {
		t.Fatalf("changes %+v left out %+v", c.Changes, c.LeftOut)
	}
}

func TestTurnCaptureRefusals(t *testing.T) {
	e := newTurnEnv(t)
	plain := t.TempDir()
	if _, err := e.ts.Capture(ctx, plain, ""); !errors.Is(err, ErrTurnsNotGit) {
		t.Fatalf("plain folder: %v", err)
	}
	bare := filepath.Join(t.TempDir(), "b.git")
	rawGit(t, filepath.Dir(bare), "init", "-q", "--bare", bare)
	if _, err := e.ts.Capture(ctx, bare, ""); !errors.Is(err, ErrTurnsBare) {
		t.Fatalf("bare: %v", err)
	}
	sub := filepath.Join(e.repo, "sub")
	write(t, filepath.Join(sub, "x.txt"), "x\n")
	if _, err := e.ts.Capture(ctx, sub, ""); !errors.Is(err, ErrTurnsNotTop) {
		t.Fatalf("subfolder: %v", err)
	}
	rawGit(t, e.repo, "config", "core.sparseCheckout", "true")
	if _, err := e.ts.Capture(ctx, e.repo, ""); !errors.Is(err, ErrTurnsSparse) {
		t.Fatalf("core.sparseCheckout: %v", err)
	}
	rawGit(t, e.repo, "config", "core.sparseCheckout", "false")
	rawGit(t, e.repo, "update-index", "--skip-worktree", "k.txt")
	if _, err := e.ts.Capture(ctx, e.repo, ""); !errors.Is(err, ErrTurnsSparse) {
		t.Fatalf("skip-worktree entry: %v", err)
	}
	rawGit(t, e.repo, "update-index", "--no-skip-worktree", "k.txt")
	rawGit(t, e.repo, "config", "index.sparse", "true")
	if _, err := e.ts.Capture(ctx, e.repo, ""); !errors.Is(err, ErrTurnsSparse) {
		t.Fatalf("sparse index: %v", err)
	}
}

func TestTurnCaptureUnreadableIndexFails(t *testing.T) {
	e := newTurnEnv(t)
	idx := filepath.Join(e.repo, ".git", "index")
	if err := os.Chmod(idx, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(idx, 0o644)
	if f, err := os.Open(idx); err == nil {
		f.Close()
		t.Skip("running as a user who can read any file")
	}
	if _, err := e.ts.Capture(ctx, e.repo, ""); err == nil || !strings.Contains(err.Error(), "index") {
		t.Fatalf("unreadable index: %v", err)
	}
	if err := os.Chmod(idx, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(idx); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, "")
	if got := rawGit(t, e.repo, "ls-tree", "-r", "--name-only", "HEAD"); got == "" || c.Base == "" {
		t.Fatal("missing index: no baseline")
	}
}

func TestTurnCaptureChangeDuringCaptureRetriesThenMarksIncomplete(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	defer func() { turnAfterAdd = nil }()
	f := filepath.Join(e.repo, "f.txt")
	var passes []int
	turnAfterAdd = func(pass int) {
		passes = append(passes, pass)
		if pass == 1 {
			write(t, f, "pass 1\n")
		}
	}
	write(t, f, "pass 0\n")
	c := e.capture(t, base)
	if len(passes) != 2 || c.Incomplete != 0 {
		t.Fatalf("one change during the read: passes %v incomplete %d", passes, c.Incomplete)
	}
	if got, _ := e.side(t, c.Record, "after", "f.txt"); got != "pass 1\n" {
		t.Fatalf("the retry did not read the new content: %q", got)
	}
	passes = nil
	turnAfterAdd = func(pass int) {
		passes = append(passes, pass)
		write(t, f, "pass "+string(rune('a'+pass))+"\n")
	}
	c2 := e.capture(t, c.Base)
	if len(passes) != 3 || c2.Incomplete != 1 {
		t.Fatalf("changing on every pass: passes %v incomplete %d", passes, c2.Incomplete)
	}
	if !c2.End.After(c2.Start) && !c2.End.Equal(c2.Start) {
		t.Fatal("end before start")
	}
	if time.Since(c2.Start) > time.Minute {
		t.Fatal("start time is not the capture's")
	}
}
