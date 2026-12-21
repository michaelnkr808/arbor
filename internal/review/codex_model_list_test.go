package review

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func catalogCodex(t *testing.T, h *fakeHost) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\necho \"$*\" >> " + calls + "\n" +
		"echo '{\"models\":[{\"slug\":\"gpt-a\",\"visibility\":\"list\"},{\"slug\":\"gpt-b\",\"visibility\":\"list\"},{\"slug\":\"gpt-h\",\"visibility\":\"hide\"}]}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = bin; return c }
	return calls
}

func openPicker(t *testing.T, h *fakeHost, roles ...workspace.Role) (*State, ModelsMsg, bool) {
	t.Helper()
	h.ws = workspace.Open(t.TempDir())
	if err := os.MkdirAll(h.ws.RolesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, r := range roles {
		text := "---\nname: " + r.Name + "\nkind: review\nbackend: " + r.Backend + "\nmodel: " + r.Model + "\n---\nBE QUICK\n"
		if err := os.WriteFile(filepath.Join(h.ws.RolesDir(), string(rune('a'+i))+".md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rv, cmd := HandleTarget(h, nil, TargetMsg{Target: Target{Branch: "feature", Base: "main"}})
	if rv == nil {
		t.Fatalf("no picker: %q", h.notice)
	}
	if cmd == nil {
		return rv, ModelsMsg{}, false
	}
	return rv, run(t, cmd).(ModelsMsg), true
}

func TestThePickerOnACodexRowStartsTheReadOnceAndAfterwardsOffersTheList(t *testing.T) {
	h := newHost()
	calls := catalogCodex(t, h)
	rv := pickerOn(h, "", codexRole("gpt-own"), claudeRole("opus"))
	if got := rv.Models[0].Options; !slices.Equal(got, []string{"gpt-own", ""}) {
		t.Fatalf("while loading: %q", got)
	}
	cmd := rv.readCodexModels(h)
	if cmd == nil {
		t.Fatal("no read started on a Codex row")
	}
	if rv.readCodexModels(h) != nil {
		t.Error("a second read started")
	}
	rv.HandleKey(h, key("l"))
	msg := run(t, cmd).(ModelsMsg)
	if msg.Err != nil || !slices.Equal(msg.Names, []string{"gpt-a", "gpt-b"}) {
		t.Fatalf("msg %+v", msg)
	}
	HandleModels(h, rv, msg)
	if got := rv.Models[0].Options; !slices.Equal(got, []string{"gpt-own", "gpt-a", "gpt-b", ""}) {
		t.Errorf("with the list: %q", got)
	}
	if rv.Models[0].Model() != "" || rv.Models[0].Start != 0 {
		t.Errorf("cursor on %q, start %d: the cursor did not stay on default", rv.Models[0].Model(), rv.Models[0].Start)
	}
	data, _ := os.ReadFile(calls)
	if strings.TrimSpace(string(data)) != "debug models" {
		t.Errorf("calls %q", data)
	}
}

func TestTheReadStartsOnlyWhenThePickerIsOnACodexRow(t *testing.T) {
	h := newHost()
	catalogCodex(t, h)
	rv, _, started := openPicker(t, h, claudeRole("opus"))
	if started || h.claims != 0 {
		t.Fatalf("a read started on a Claude row (started %v, claims %d)", started, h.claims)
	}
	cmd, _ := rv.HandleKey(h, tabKey())
	if cmd == nil {
		t.Fatal("Tab to Codex started no read")
	}
	if cmd, _ = rv.HandleKey(h, tabKey()); cmd != nil {
		t.Error("Tab back to Claude started a read")
	}
	if cmd, _ = rv.HandleKey(h, tabKey()); cmd != nil {
		t.Error("Tab to Codex again started a second read")
	}
}

func TestTheReadStartsWhenThePickerOpensOnACodexRoleAndWhenTheCursorMovesToOne(t *testing.T) {
	h := newHost()
	catalogCodex(t, h)
	_, msg, started := openPicker(t, h, codexRole("gpt-own"))
	if !started || msg.Err != nil || len(msg.Names) != 2 {
		t.Fatalf("opening on a Codex role: started %v msg %+v", started, msg)
	}
	h2 := newHost()
	catalogCodex(t, h2)
	rv, _, started := openPicker(t, h2, claudeRole("opus"), codexRole("gpt-own"))
	if started {
		t.Fatal("opened on Claude yet a read started")
	}
	if rv.Roles[0].Backend == workspace.BackendCodex {
		t.Fatal("test setup: first role is on Codex")
	}
	cmd, _ := rv.HandleKey(h2, key("j"))
	if cmd == nil {
		t.Error("moving to a Codex row started no read")
	}
}

func TestACursorOnANameThatStillExistsStaysOnIt(t *testing.T) {
	h := newHost()
	rv := pickerOn(h, "", codexRole("gpt-own"))
	rv.HandleKey(h, key("l"))
	HandleModels(h, rv, ModelsMsg{Names: []string{"x", "gpt-own", "y"}})
	if got := rv.Models[0]; got.Model() != "" || !slices.Equal(got.Options, []string{"x", "gpt-own", "y", ""}) || got.Start != 1 {
		t.Errorf("row %+v", got)
	}
	rv.HandleKey(h, key("h"))
	HandleModels(h, rv, ModelsMsg{Names: []string{"y", "x", "gpt-own"}})
	if got := rv.Models[0]; got.Model() != "y" || got.Start != 2 {
		t.Errorf("cursor on %q, start %d", got.Model(), got.Start)
	}
}

func TestTheListReachesTheCodexRowThatIsHiddenWhileAnotherProviderShows(t *testing.T) {
	h := newHost()
	h.settings = map[string]string{keys.Codex: "gpt-s"}
	rv := pickerOn(h, "", claudeRole("opus"))
	HandleModels(h, rv, ModelsMsg{Names: []string{"gpt-a", "gpt-s"}})
	if rv.Models[0].Model() != "opus" || !slices.Equal(rv.Models[0].Options, keys.ClaudeModels) {
		t.Errorf("the Claude row changed: %q", rv.Models[0].Options)
	}
	tab(rv, h)
	if got := rv.Models[0]; !slices.Equal(got.Options, []string{"gpt-a", "gpt-s", ""}) || got.Model() != "gpt-s" {
		t.Errorf("switched row %q on %q", got.Options, got.Model())
	}
}

func TestAChosenNameNotInTheListStaysSelectable(t *testing.T) {
	h := newHost()
	rv := pickerOn(h, "", codexRole("old-model"))
	HandleModels(h, rv, ModelsMsg{Names: []string{"gpt-a"}})
	if got := rv.Models[0]; !slices.Equal(got.Options, []string{"old-model", "gpt-a", ""}) || got.Model() != "old-model" {
		t.Errorf("row %q on %q", got.Options, got.Model())
	}
}

func TestAFailedReadKeepsTheShortListAndOnlyLogsOneLine(t *testing.T) {
	h := newHost()
	rv := pickerOn(h, "", codexRole("gpt-own"))
	rv.HandleKey(h, key("l"))
	HandleModels(h, rv, ModelsMsg{Err: errors.New("codex debug models took too long")})
	if got := rv.Models[0]; !slices.Equal(got.Options, []string{"gpt-own", ""}) || got.Model() != "" {
		t.Errorf("row %q on %q", got.Options, got.Model())
	}
	if len(h.logged) != 1 || !strings.Contains(h.logged[0], "took too long") || h.notice != "" {
		t.Errorf("logged %q notice %q", h.logged, h.notice)
	}
	if h.catalog != nil {
		t.Errorf("a failure stored a list: %q", h.catalog)
	}
}

func TestANextPickerOpensWithTheListAlreadyThere(t *testing.T) {
	h := newHost()
	h.catalog = []string{"gpt-a", "gpt-b"}
	h.claims = 1
	rv := pickerOn(h, "", codexRole("gpt-b"))
	if got := rv.Models[0]; !slices.Equal(got.Options, []string{"gpt-a", "gpt-b", ""}) || got.Model() != "gpt-b" {
		t.Errorf("row %q on %q", got.Options, got.Model())
	}
	if rv.readCodexModels(h) != nil {
		t.Error("a read started although the list is there")
	}
}

func TestAReadThatTimedOutOrFoundNoCodexIsTriedAgainByTheNextPicker(t *testing.T) {
	retry := map[string]error{
		"time limit":    &codexcli.Error{Op: "debug models", TimedOut: true, Cause: errors.New("killed")},
		"not installed": codexcli.ErrNotInstalled,
	}
	stay := map[string]error{
		"no entries": &codexcli.Error{Op: "debug models", Cause: codexcli.ErrNoModels},
		"too large":  &codexcli.Error{Op: "debug models", Cause: codexcli.ErrModelsTooLarge},
		"bad json":   errors.New("invalid character"),
		"cancelled":  &codexcli.Error{Op: "debug models", Canceled: true, Cause: errors.New("killed")},
	}
	for name, err := range retry {
		h := newHost()
		rv := pickerOn(h, "", codexRole("gpt-own"))
		if rv.readCodexModels(h) == nil {
			t.Fatalf("%s: no first read", name)
		}
		if rv.readCodexModels(h) != nil {
			t.Fatalf("%s: a second read started while the first ran", name)
		}
		HandleModels(h, rv, ModelsMsg{Err: err})
		if rv.readCodexModels(h) == nil {
			t.Errorf("%s: the claim was not freed", name)
		}
	}
	for name, err := range stay {
		h := newHost()
		rv := pickerOn(h, "", codexRole("gpt-own"))
		rv.readCodexModels(h)
		HandleModels(h, rv, ModelsMsg{Err: err})
		if rv.readCodexModels(h) != nil {
			t.Errorf("%s: the read was tried again", name)
		}
	}
}
