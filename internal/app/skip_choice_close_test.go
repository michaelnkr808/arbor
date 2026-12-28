package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestACloseKeepsSkipOnlyWhenThePersonChoseItOrTheIdentityNamesNoMode(t *testing.T) {
	const said = "without skip: its One identity names auto mode now"
	for _, r := range skipRecords {
		t.Run(r.name, func(t *testing.T) {
			eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
				hasSkip := k.Launch().SkipFlag != ""
				c := handedOn(t, k)
				c.writeRole(t, "one.md", "---\nname: One\nkind: agent\nbackend: any\n"+r.identity+"---\nYou help.\n")
				c.runsAs(t, r.role)
				c.node(t).SkipPermissions, c.node(t).SkipChosen = hasSkip, hasSkip && r.chosen
				st := c.m.agents.Inner().Started[c.name]
				st.Role, st.Skip, st.SkipChosen = r.role, hasSkip, hasSkip && r.chosen
				c.m.agents.Inner().Started[c.name] = st
				c.asks(t)
				if tells := strings.Contains(c.question, said); tells != (hasSkip && !r.keeps) {
					t.Errorf("the question: %q", c.question)
				}
				c.goesThrough(t)
				if n := c.node(t); n.SkipPermissions != (hasSkip && r.keeps) || n.SkipChosen != (hasSkip && r.chosen) {
					t.Errorf("its record says skip %v, chosen %v", n.SkipPermissions, n.SkipChosen)
				}
			})
		})
	}
}
