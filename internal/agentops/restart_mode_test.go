package agentops

import "testing"

type modeHost struct {
	*fakeHost
	asked int
}

func (h *modeHost) WithoutStraySkip(l RestartLaunch) RestartLaunch {
	h.asked++
	l.Skip, l.Permission = false, "auto"
	return l
}

func TestRestartOfAnAgentStartedByHandDropsAStraySkip(t *testing.T) {
	h := newFakeHost(t)
	mh := &modeHost{fakeHost: h}
	st := &State{}
	h.self = st
	st.Start(mh)
	row := restartRow("hand", 5150)
	h.launches = map[int]RestartLaunch{5150: {Model: "opus", Skip: true, Permission: "auto"}}
	it, why := st.restartItemFor(row)
	if why != "" {
		t.Fatalf("refused: %q", why)
	}
	if mh.asked != 1 || it.Launch.Skip || it.Launch.Permission != "auto" || it.Launch.Model != "opus" {
		t.Errorf("asked %d, launch = %+v, want auto alone and the model kept", mh.asked, it.Launch)
	}
}
