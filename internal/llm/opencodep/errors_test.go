package opencodep

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
)

func fixture(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

func failure(t *testing.T, f *fake, req llm.Request) string {
	t.Helper()
	ev := last(collect(t, f.p.Stream(context.Background(), req)))
	if ev.Kind != llm.EventError {
		t.Fatalf("last event %+v", ev)
	}
	return ev.Err.Error()
}

func TestTheFreeLimitIsSaidPlainly(t *testing.T) {
	f := newFake(t, "", fixture(t, "free-limit.jsonl")...)
	t.Setenv("FAKE_EXIT", "1")
	got := failure(t, f, one("x"))
	for _, want := range []string{"free messages for today are used up", "Choose another model", "Free usage limit reached."} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	f.noJobLeft()
}

func TestTheFreeLimitIsRecognisedByOpenCodesOwnWordsToo(t *testing.T) {
	line := `{"type":"error","sessionID":"ses_child1","error":{"type":"provider.other","message":"You've used today's free messages. They reset at 1:38 PM."}}`
	f := newFake(t, "", line)
	got := failure(t, f, one("x"))
	if !strings.Contains(got, "free messages for today are used up") || !strings.Contains(got, "They reset at 1:38 PM.") {
		t.Errorf("got %q", got)
	}
}

func TestRunningOutOfCreditIsSaidPlainly(t *testing.T) {
	for _, line := range []string{
		`{"type":"error","sessionID":"ses_child1","error":{"type":"provider.budget-limit","message":"Workspace usage limit reached. Model use is paused until the limit resets."}}`,
		`{"type":"error","sessionID":"ses_child1","error":{"type":"provider.go-limit","message":"OpenCode Go weekly usage limit reached. Switch to a free model, or turn on Extra Usage on the Go page in OpenCode Console to keep going."}}`,
		`{"type":"error","sessionID":"ses_child1","error":{"type":"provider.api","message":"Acme is out of credits"}}`,
		`{"type":"error","sessionID":"ses_child1","error":{"type":"provider.api","message":"429 insufficient_quota: You exceeded your current quota"}}`,
	} {
		f := newFake(t, "", line)
		got := failure(t, f, one("x"))
		if !strings.Contains(got, "no credit or usage left") || !strings.Contains(got, "OpenCode said: ") {
			t.Errorf("%s: got %q", line, got)
		}
	}
}

func TestAnErrorWithoutAMessageShowsWhatOpenCodeWroteToStderr(t *testing.T) {
	line := `{"type":"error","sessionID":"ses_child1","error":{"type":"provider.unknown"}}`
	f := newFake(t, "", line)
	t.Setenv("FAKE_EXIT", "1")
	t.Setenv("FAKE_STDERR", "the provider hung up")
	got := failure(t, f, one("x"))
	if !strings.Contains(got, "provider.unknown") || !strings.Contains(got, "the provider hung up") {
		t.Errorf("got %q", got)
	}
}

func TestAnErrorWithoutAMessageOrStderrShowsTheErrorItself(t *testing.T) {
	line := `{"type":"error","sessionID":"ses_child1","error":{"code":42}}`
	f := newFake(t, "", line)
	got := failure(t, f, one("x"))
	if !strings.Contains(got, `"code":42`) {
		t.Errorf("got %q", got)
	}
}

func TestAnErrorWhoseFieldsHaveOtherShapesIsNeverDropped(t *testing.T) {
	for line, want := range map[string]string{
		`{"type":"error","sessionID":"ses_child1","error":"plain words"}`:                                         "OpenCode: plain words",
		`{"type":"error","sessionID":"ses_child1","error":{"name":"APIError","data":{"message":"rate limited"}}}`: "OpenCode: rate limited",
		`{"type":"error","sessionID":"ses_child1","error":{"type":"x.y","message":{"text":"nested"}}}`:            `"text":"nested"`,
		`{"type":"error","sessionID":"ses_child1"}`:                                                               `{"type":"error"`,
		`{"type":"error","sessionID":"ses_child1","part":"odd","error":{"message":"still read"}}`:                 "OpenCode: still read",
	} {
		f := newFake(t, "", line)
		if got := failure(t, f, one("x")); !strings.Contains(got, want) {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}

func TestLinesThatAreNotOpenCodesEventsAreKeptForTheMessage(t *testing.T) {
	f := newFake(t, "", stepStart, "Error: the config file is broken", `{"type":"text","part":{"text":5}}`)
	t.Setenv("FAKE_EXIT", "1")
	got := failure(t, f, one("x"))
	if !strings.Contains(got, "Error: the config file is broken") || !strings.Contains(got, `"text":5`) {
		t.Errorf("got %q", got)
	}
}

func TestRetriesArriveAsProgressAndTheLastErrorIsTheAnswer(t *testing.T) {
	f := newFake(t, "", fixture(t, "retries-then-transport-error.jsonl")...)
	t.Setenv("FAKE_EXIT", "1")
	var mu sync.Mutex
	var seen []string
	req := one("x")
	req.Progress = func(s string) {
		mu.Lock()
		seen = append(seen, s)
		mu.Unlock()
	}
	got := failure(t, f, req)
	if got != "OpenCode: ECONNREFUSED: Unable to connect. Is the computer able to access the url?" {
		t.Errorf("error %q", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 10 || seen[0] != "OpenCode is retrying (attempt 2): ECONNREFUSED: Unable to connect. Is the computer able to access the url?" || !strings.HasPrefix(seen[9], "OpenCode is retrying (attempt 11)") {
		t.Errorf("progress %q", seen)
	}
}

func TestAJobThatStopsWhileRetryingSaysWhatItWasWaitingFor(t *testing.T) {
	f := newFake(t, "", fixture(t, "retries-then-transport-error.jsonl")[:3]...)
	t.Setenv("FAKE_EXIT", "1")
	got := failure(t, f, one("x"))
	if !strings.Contains(got, "OpenCode ended unexpectedly") || !strings.Contains(got, "was retrying (attempt 3): ECONNREFUSED") {
		t.Errorf("got %q", got)
	}
}

func TestTheModelErrorFromARealRunIsShown(t *testing.T) {
	f := newFake(t, "", fixture(t, "no-route.jsonl")...)
	t.Setenv("FAKE_EXIT", "1")
	if got := failure(t, f, one("x")); got != "OpenCode: Model unavailable: nope/nothing" {
		t.Errorf("got %q", got)
	}
}

func TestEveryJobTurnsOffYourPluginsAndMCPServers(t *testing.T) {
	f := newFake(t, "", stepFinish)
	collect(t, f.p.Stream(context.Background(), one("x")))
	config := f.read("config")
	for _, want := range []string{
		`{"action":"plugin.use","effect":"deny","resource":"*"}`,
		`{"action":"mcp.use","effect":"deny","resource":"*"}`,
	} {
		if !strings.Contains(config, want) {
			t.Errorf("config %s lacks %s", config, want)
		}
	}
}
