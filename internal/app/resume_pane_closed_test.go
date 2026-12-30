package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bossFailsToStart(t *testing.T, p *pauseEnv) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \"$*\" in *new-session*' -s boss '*) echo 'no room for boss' >&2; exit 1;; esac\nexec '" + p.desk.TmuxBin + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p.desk.TmuxBin = bin
}

func TestABringBackWaitsForTheAnswerAfterAnotherWindowClosedThePane(t *testing.T) {
	for name, fails := range map[string]bool{"the start works": false, "the start fails": true} {
		t.Run(name, func(t *testing.T) {
			p := realRun(t)
			if fails {
				bossFailsToStart(t, p)
			}
			p.onHeading()
			cmd := pressCmd(p.m, "y")
			b := p.m.pauseAll
			if b == nil || b.cur == nil || !b.cur.folded || b.cur.name != "boss" {
				t.Fatalf("boss is not under way: %q", p.m.notice)
			}
			it := b.cur
			delete(p.m.tree.State().Nodes, it.node)
			p.m.afterReload(map[string]bool{it.node: true}, nil, "", nil)
			p.m.pauseAllNext()
			if b.cur != it {
				t.Fatalf("the run went on without boss's answer: %q", p.m.notice)
			}
			pauseFlow(p.m, cmd)
			endRun(t, p, func() {})
			log := closeLogText(p.m)
			want := "Brought back 3 of 3 agents"
			if fails {
				want = "Brought back 2 of 3 agents"
				if !strings.Contains(it.why, "no room for boss") || !strings.Contains(log, "not back: boss: ") {
					t.Errorf("why %q\n%s", it.why, log)
				}
			}
			if !strings.HasPrefix(p.m.notice, want) {
				t.Errorf("notice %q, want %q\n%s", p.m.notice, want, log)
			}
		})
	}
}
