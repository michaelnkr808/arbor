package inboxview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestRequestItemsSayWhoAsksForWhat(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	spec := RequestItem(workspace.RequestSnapshot{Hash: "h1", Facts: "model opus · skips permission prompts", Request: workspace.Request{ID: "r1", Kind: workspace.RequestSpecialist, Lead: "boss", Craft: "Literature", Name: "lit", Why: "related work", Created: now, State: workspace.RequestWaiting}}, now)
	if spec.Kind != KindRequest || spec.Title != "Literature specialist lit, from boss's pane: related work" || spec.RequestID != "r1" || spec.Hash != "h1" || spec.Dismissable() {
		t.Errorf("specialist item %+v", spec)
	}
	if spec.Short != "Literature specialist lit, from boss's pane" || spec.Line != "related work" || !strings.Contains(spec.Detail, "skips permission prompts") {
		t.Errorf("specialist lines %+v", spec)
	}
	both := RequestItem(workspace.RequestSnapshot{Hash: "h3", Facts: "model sonnet", Request: workspace.Request{ID: "r3", Kind: workspace.RequestNewSpecialist, Lead: "boss", Craft: "Stats", Name: "web-stats", Why: "numbers", Created: now, State: workspace.RequestWaiting}}, now)
	if both.Title != "new specialist web-stats with a new identity Stats, from boss's pane: numbers" || both.Short != "new specialist web-stats with a new identity Stats, from boss's pane" ||
		both.Line != "numbers" || both.Detail != "model sonnet" || both.RequestKind != string(workspace.RequestNewSpecialist) || both.Hash != "h3" {
		t.Errorf("new specialist item %+v", both)
	}
	craft := RequestItem(workspace.RequestSnapshot{Facts: "model sonnet", Request: workspace.Request{ID: "r2", Kind: workspace.RequestCraft, Lead: "boss", Craft: "Stats", Created: now, State: workspace.RequestWaiting}}, now)
	if craft.Title != "new identity Stats, from boss's pane" || craft.Line != "model sonnet" || craft.RequestKind != string(workspace.RequestCraft) {
		t.Errorf("identity item %+v", craft)
	}
}

func TestRequestsComeRightAfterNeedsYouAndHideWhenEmpty(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var s State
	s.TakeFlags([]Item{{Kind: KindFlag, ID: "flag:p:1", Key: "k", Title: "flag 1", When: now}}, "")
	needs := []Item{{Kind: KindNeeds, ID: "agent:a", Title: "a", When: now}}
	rows := func() string {
		var names []string
		for _, r := range s.Rows(s.Items(needs), now, 80) {
			names = append(names, r.Name)
		}
		return strings.Join(names, "|")
	}
	if strings.Contains("|"+rows(), "|requests ·") {
		t.Errorf("an empty Requests group is drawn: %s", rows())
	}
	s.TakeRequests([]Item{RequestItem(workspace.RequestSnapshot{Request: workspace.Request{ID: "r1", Kind: workspace.RequestCraft, Lead: "boss", Craft: "Stats", Created: now}}, now)})
	got := rows()
	n, r, p := strings.Index(got, "needs you"), strings.Index(got, "|requests · 1"), strings.Index(got, "pull requests")
	if !(n >= 0 && n < r && r < p) {
		t.Errorf("order: %s", got)
	}
	items := s.Items(needs)
	if items[0].Kind != KindNeeds || items[1].Kind != KindRequest || items[len(items)-1].Kind != KindFlag {
		t.Errorf("items %+v", items)
	}
}

func TestRetireFlagsAfterTheDaysAndANewKeyAfterNewActivity(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	idle := []IdleSpecialist{{Key: "k", Name: "spec", ProjectID: "p", Since: now.Add(-4 * 24 * time.Hour)}, {Key: "k2", Name: "fresh", ProjectID: "p", Since: now.Add(-time.Hour)}}
	got := RetireFlags(idle, 3, now)
	if len(got) != 1 || got[0].Short != "spec idle 4 days" || !got[0].Retire || got[0].RowKey != "k" || !got[0].Dismissable() {
		t.Fatalf("flags %+v", got)
	}
	if RetireFlags(idle, 0, now) != nil {
		t.Error("flags with the offer off")
	}
	idle[0].Since = now.Add(-5 * 24 * time.Hour)
	if again := RetireFlags(idle, 3, now); again[0].Key == got[0].Key {
		t.Error("a new idle spell has the old dismiss key")
	}
}
