package workspace

import (
	"os"
	"strings"
	"testing"
	"time"
)

func deliveredDesk(t *testing.T) (*Workspace, string) {
	t.Helper()
	w, p := briefProject(t)
	return w, p.ID
}

func TestADeliveredMessageIsRecordedPrivatelyWithoutItsText(t *testing.T) {
	w, id := deliveredDesk(t)
	at := time.Now().Add(-time.Minute)
	if _, err := w.RecordDelivered(id, Delivered{ID: NewHeldID(), From: "lead", To: "tester", At: at}); err != nil {
		t.Fatal(err)
	}
	got, err := w.ReadDelivered(id)
	if err != nil || len(got) != 1 || got[0].From != "lead" || got[0].To != "tester" || !got[0].At.Equal(at) {
		t.Fatalf("read back %+v (%v)", got, err)
	}
	fi, err := os.Stat(w.DeliveredPath(id))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v (%v), want 0600", fi.Mode(), err)
	}
	b, _ := os.ReadFile(w.DeliveredPath(id))
	if strings.Contains(string(b), "text") {
		t.Errorf("the record has a text field: %s", b)
	}
}

func TestDeliveredKeepsTheNewestPerAgentAndDropsOldOnes(t *testing.T) {
	now := time.Now()
	var all []Delivered
	for i := range 60 {
		all = append(all, Delivered{ID: NewHeldID(), From: "a", To: "b", At: now.Add(-time.Duration(i) * time.Minute)})
	}
	all = append(all, Delivered{ID: NewHeldID(), From: "c", To: "d", At: now.Add(-8 * 24 * time.Hour)},
		Delivered{ID: NewHeldID(), From: "e", To: "a", At: now.Add(-3 * time.Hour)})
	got := keepDelivered(all, now)
	if len(got) != deliveredPerAgent+1 || got[0].ID != all[0].ID || got[len(got)-1].From != "e" {
		t.Errorf("kept %d, first %+v, last %+v", len(got), got[0], got[len(got)-1])
	}
}

func TestDeliveredFollowsARename(t *testing.T) {
	w, id := deliveredDesk(t)
	for _, d := range []Delivered{{From: "old", To: "tester"}, {From: "tester", To: "old"}, {From: "tester", To: "other"}} {
		d.ID, d.At = NewHeldID(), time.Now()
		if _, err := w.RecordDelivered(id, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.CarryDelivered(id, "old", "new"); err != nil {
		t.Fatal(err)
	}
	got, _ := w.ReadDelivered(id)
	n := 0
	for _, d := range got {
		if d.From == "old" || d.To == "old" {
			t.Errorf("still under the old name: %+v", d)
		}
		if d.From == "new" || d.To == "new" {
			n++
		}
	}
	if len(got) != 3 || n != 2 {
		t.Errorf("%d records, %d under the new name", len(got), n)
	}
}

func TestADamagedDeliveredFileIsRefusedAndTheNextDeliveryReplacesIt(t *testing.T) {
	w, id := deliveredDesk(t)
	d := Delivered{ID: NewHeldID(), From: "a", To: "b", At: time.Now()}
	if _, err := w.RecordDelivered(id, d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.DeliveredPath(id), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ReadDelivered(id); err == nil {
		t.Error("a damaged file read without an error")
	}
	if got, err := w.RecordDelivered(id, d); err != nil || len(got) != 1 {
		t.Errorf("after the next delivery: %+v (%v)", got, err)
	}
}
