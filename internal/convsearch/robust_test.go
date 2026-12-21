package convsearch

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
)

func manyFiles(t *testing.T, r rig, n, per int) {
	t.Helper()
	for i := range n {
		var lines []string
		for j := range per {
			lines = append(lines, cl(t, "user", i*10+j, r.proj, fmt.Sprintf("word %d-%d", i, j)))
		}
		writeLines(t, r.conv(r.proj, fmt.Sprintf("conv-%03d", i)), i*10+9, lines...)
	}
}

func TestCancelMidScanWithSeveralWorkersPassesNothingAfter(t *testing.T) {
	r := newRig(t)
	manyFiles(t, r, 40, 2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	o := r.opts()
	o.Workers = 4
	o.OnHits = func([]Hit) {
		calls.Add(1)
		cancel()
	}
	q, _ := ParseQuery("word")
	if _, err := Scan(ctx, q, o); err != context.Canceled {
		t.Fatalf("err = %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != 1 {
		t.Errorf("OnHits called %d times; after the cancel it must not be called", n)
	}
}

func TestABlockedCallbackDoesNotHangTheScan(t *testing.T) {
	r := newRig(t)
	manyFiles(t, r, 20, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release, started := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var calls atomic.Int32
	o := r.opts()
	o.Workers = 4
	o.OnHits = func([]Hit) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
	}
	go func() {
		<-started
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	q, _ := ParseQuery("word")
	done := make(chan error, 1)
	go func() { _, err := Scan(ctx, q, o); done <- err }()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Errorf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Scan hung on a blocked OnHits")
	}
	close(release)
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != 1 {
		t.Errorf("OnHits called %d times after the cancel", n)
	}
}

func TestEarlyStopWithSeveralWorkers(t *testing.T) {
	r := newRig(t)
	manyFiles(t, r, 30, 5)
	key := func(res Result) []string {
		var out []string
		for _, h := range res.Hits {
			out = append(out, fmt.Sprintf("%s:%d", h.ConversationID, h.Line))
		}
		return out
	}
	o := r.opts()
	o.MaxHits = 7
	o.Workers = 1
	one := search(t, "word", o)
	for _, w := range []int{4, 8} {
		o.Workers = w
		var batches atomic.Int32
		o.OnHits = func([]Hit) { batches.Add(1) }
		res := search(t, "word", o)
		if got, want := strings.Join(key(res), " "), strings.Join(key(one), " "); got != want {
			t.Errorf("%d workers: %s, one worker: %s", w, got, want)
		}
		if res.Complete || res.Files >= 30 || int(batches.Load()) != res.Files {
			t.Errorf("%d workers: complete %v, files %d, batches %d", w, res.Complete, res.Files, batches.Load())
		}
	}
}

func TestASymlinkedSubagentsFolderIsNotFollowed(t *testing.T) {
	r := newRig(t)
	sid := "abc-123"
	writeLines(t, r.conv(r.proj, sid), 10, cl(t, "user", 1, r.proj, "start"))
	elsewhere := filepath.Join(t.TempDir(), "subs")
	writeLines(t, filepath.Join(elsewhere, "agent-x1.jsonl"), 10, cl(t, "assistant", 2, r.proj, []any{text("linked words")}))
	sdir := filepath.Join(filepath.Dir(r.conv(r.proj, sid)), sid)
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(sdir, "subagents")); err != nil {
		t.Fatal(err)
	}
	o := r.opts()
	o.Subagents = true
	if res := search(t, "linked", o); len(res.Hits) != 0 {
		t.Errorf("followed the link: %q", texts(res))
	}
}

func TestAFileSwappedForALinkIsNotFollowed(t *testing.T) {
	r := newRig(t)
	p := r.conv(r.proj, "swap")
	writeLines(t, p, 10, cl(t, "user", 1, r.proj, "nothing here"))
	srcs := claudeSources(r.claude, newFolders([]string{r.proj}), nil, false)
	if len(srcs) != 1 {
		t.Fatalf("sources %+v", srcs)
	}

	target := filepath.Join(t.TempDir(), "t.jsonl")
	writeLines(t, target, 10, cl(t, "user", 1, r.proj, "secret words"))
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	q, _ := ParseQuery("secret")
	o := r.opts()
	s := &scan{q: q, o: &o, f: newFolders(o.Folders), srcs: srcs, complete: true, kept: nil}
	o.MaxHits, o.MaxPerConversation = 10, 10
	s.file(context.Background(), bufio.NewReader(nil), srcs[0])
	if len(s.kept) != 0 || s.files != 1 {
		t.Errorf("read through the link: kept %+v, files %d", s.kept, s.files)
	}
	if _, err := openRegular(p); err == nil {
		t.Error("openRegular opened a link")
	}
}

func TestANamedPipeIsRefusedWithoutBlocking(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pipe.jsonl")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal("could not make a named pipe for the test:", err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := openRegular(p)
		if f != nil {
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a named pipe was opened as a transcript")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("opening a named pipe blocked")
	}
}

func TestARecordedFolderWithDotDot(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "out"), 10, cl(t, "user", 1, r.proj+"/../elsewhere", "dotdot words"))
	writeLines(t, r.conv(r.proj, "in"), 11, cl(t, "user", 1, r.proj+"/sub/..", "dotdot words"))
	writeLines(t, r.conv(r.proj, "rel"), 12, cl(t, "user", 1, "code/app", "dotdot words"))
	res := search(t, "dotdot", r.opts())
	if len(res.Hits) != 1 || res.Hits[0].ConversationID != "in" {
		t.Errorf("got %+v", res.Hits)
	}
}

type endless struct{ n atomic.Int64 }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	e.n.Add(int64(len(p)))
	return len(p), nil
}

func TestEachLineChecksCancelWithinAHugeLine(t *testing.T) {
	src := &endless{}
	done := make(chan struct{})
	go func() {
		_ = eachLine(bufio.NewReaderSize(src, readBufBytes), func() bool { return true }, func([]byte) bool { return true })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("eachLine never asked whether to stop")
	}
	if n := src.n.Load(); n > cancelBytes+2*readBufBytes {
		t.Errorf("read %d bytes before stopping", n)
	}
}

func TestLongFolderNamesClaudeCodeCuts(t *testing.T) {
	r := newRig(t)
	long := filepath.Join(r.proj, strings.Repeat("x", 80), strings.Repeat("y", 80), strings.Repeat("z", 80))
	slug := crew.Slug(long)
	if len(slug) <= maxSlug {
		t.Fatalf("slug only %d long", len(slug))
	}
	o := r.opts()
	o.Folders = []string{long}
	dir := filepath.Join(r.claude, "projects", slug[:maxSlug]+"-1a2b3c")
	writeLines(t, filepath.Join(dir, "mine.jsonl"), 10, cl(t, "user", 1, long, "long folder words"))
	twin := long[:len(long)-1] + "Q"
	writeLines(t, filepath.Join(dir, "twin.jsonl"), 10, cl(t, "user", 1, twin, "long folder words"))
	res := search(t, "long folder", o)
	if len(res.Hits) != 1 || res.Hits[0].ConversationID != "mine" || res.Hits[0].Folder != long {
		t.Errorf("got %+v", res.Hits)
	}
}

func TestALongPhraseIsMarkedAsFarAsItFits(t *testing.T) {
	r := newRig(t)
	var words []string
	for i := range 30 {
		words = append(words, fmt.Sprintf("w%02d", i))
	}
	phrase := strings.Join(words, " ") + " " + strings.Repeat("q", 60)
	writeLines(t, r.conv(r.proj, "p"), 10, cl(t, "user", 1, r.proj, strings.Repeat("before ", 40)+phrase+strings.Repeat(" after", 40)))
	res := search(t, "\""+phrase+"\"", r.opts())
	if len(res.Hits) != 1 {
		t.Fatalf("got %q", texts(res))
	}
	h := res.Hits[0]
	if len(h.Marks) != 1 {
		t.Fatalf("marks %+v in %q", h.Marks, h.Text)
	}
	runes := []rune(h.Text)
	got := string(runes[h.Marks[0].Start:h.Marks[0].End])
	if !strings.HasPrefix(phrase, got) || len([]rune(got)) < maxSnippet-1 {
		t.Errorf("mark covers %q (%d characters)", got, len([]rune(got)))
	}
}
