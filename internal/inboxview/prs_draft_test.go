package inboxview

import "testing"

func TestTheFlowReadKeepsTheDraftFlag(t *testing.T) {
	pulls := parseFlowPulls([]byte(`[{"number": 7, "isDraft": true}, {"number": 8, "isDraft": false}]`))
	if pulls[7] == nil || !pulls[7].IsDraft || pulls[8] == nil || pulls[8].IsDraft {
		t.Errorf("pulls %+v %+v", pulls[7], pulls[8])
	}
}
