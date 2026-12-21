package convsearch

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestOnlyKnownSearchesOnlyTheKnownConversations(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "c-known"), 10, cl(t, "user", 1, r.proj, "light the lantern"))
	writeLines(t, r.conv(r.proj, "c-other"), 11, cl(t, "user", 2, r.proj, "another lantern"))
	codexFile(t, r, "a", 12, map[string]any{"id": "th-known", "cwd": r.proj, "originator": "codex-tui", "source": "cli"},
		cxMsg(t, 3, "user", "input_text", "codex lantern"))
	codexFile(t, r, "b", 13, map[string]any{"id": "th-other", "cwd": r.proj, "originator": "codex-tui", "source": "cli"},
		cxMsg(t, 4, "user", "input_text", "codex lantern elsewhere"))
	o := r.opts()
	o.Known = map[string]bool{"c-known": true, "th-known": true}
	all := search(t, "lantern", o)
	if len(all.Hits) != 4 {
		t.Fatalf("without OnlyKnown: %q", texts(all))
	}
	o.OnlyKnown = true
	res := search(t, "lantern", o)
	got := map[string]bool{}
	for _, h := range res.Hits {
		got[h.ConversationID] = true
		if !h.Known {
			t.Errorf("a hit of an unknown conversation: %+v", h)
		}
	}
	if len(res.Hits) != 2 || !got["c-known"] || !got["th-known"] {
		t.Errorf("OnlyKnown: %q", texts(res))
	}
	if res.Files != 3 {
		t.Errorf("files read %d, want 3: the unknown Claude conversation is never opened", res.Files)
	}
}

func TestOnReadComesAfterEachFilesHitsNewestFirst(t *testing.T) {
	r := newRig(t)
	for i, id := range []string{"c1", "c2", "c3"} {
		writeLines(t, r.conv(r.proj, id), 10*(i+1), cl(t, "user", i, r.proj, "the anchor "+id))
	}
	writeLines(t, r.conv(r.proj, "c0"), 5, cl(t, "user", 0, r.proj, "nothing here"))
	var mu sync.Mutex
	var seen []string
	o := r.opts()
	o.Workers = 1
	o.OnHits = func(h []Hit) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, "hits "+h[0].ConversationID)
	}
	o.OnRead = func(at time.Time) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, "read "+at.Sub(base).String())
	}
	search(t, "anchor", o)
	mu.Lock()
	defer mu.Unlock()
	want := []string{"hits c3", "read 30m0s", "hits c2", "read 20m0s", "hits c1", "read 10m0s", "read 5m0s"}
	if len(seen) != len(want) {
		t.Fatalf("calls %q, want %q", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("call %d: %q, want %q (all %q)", i, seen[i], want[i], seen)
		}
	}
}

func TestOnReadStopsWithTheContext(t *testing.T) {
	r := newRig(t)
	for i, id := range []string{"c1", "c2", "c3", "c4"} {
		writeLines(t, r.conv(r.proj, id), 10*(i+1), cl(t, "user", i, r.proj, "quiet "+id))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	reads := 0
	o := r.opts()
	o.Workers = 1
	o.OnRead = func(time.Time) {
		mu.Lock()
		reads++
		mu.Unlock()
		cancel()
	}
	q, err := ParseQuery("quiet")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(ctx, q, o); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if reads != 1 {
		t.Errorf("OnRead ran %d times after the cancel in its first call", reads)
	}
}
