package programs

import "testing"

func TestMuseCodeReadsItsScreenRepliesAndQuitsWithItsOwnExit(t *testing.T) {
	k := ByID(IDMuse)
	if !k.IsMuse() || k.Basic() || !k.Limited() || k.State != StateFromScreen {
		t.Fatalf("row %+v", k)
	}
	for _, a := range []Action{StartPicker, StartIdentity, Reply, Notify, Delete} {
		if !k.Allows(a) {
			t.Errorf("action %d is refused: %q", a, k.Rule(a).Reason)
		}
	}
	for _, a := range []Action{AutoReview, OutsideCheck, Headless, Drive, Fold, ReviewManual} {
		if k.Allows(a) {
			t.Errorf("action %d is allowed", a)
		}
	}
	q := k.Quit()
	if !q.Set() || q.ID != IDMuse || q.Typed != "/exit" || q.Shows != "Quit when idle" {
		t.Errorf("quit %+v", q)
	}
	for _, other := range All() {
		if other.ID != IDMuse && other.IsMuse() {
			t.Errorf("%s says it is Muse Code", other.ID)
		}
	}
	if note := k.SupportNote(); note == "" || note == ByID(IDGrok).SupportNote() {
		t.Errorf("note %q", note)
	}
}
