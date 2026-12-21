package programs

import "testing"

func TestOnlyTheOpenCodeRowKeepsTheKeysAndEachRowSaysOneRule(t *testing.T) {
	for _, k := range All() {
		l := k.Launch()
		said := 0
		for _, b := range []bool{len(l.StripEnv) > 0, l.StripOnlyShared, l.KeepsKeys} {
			if b {
				said++
			}
		}
		if said != 1 {
			t.Errorf("%s says %d of StripEnv, StripOnlyShared and KeepsKeys, want exactly one", k.Name, said)
		}
		if l.KeepsKeys != k.IsOpenCode() {
			t.Errorf("%s: KeepsKeys %v", k.Name, l.KeepsKeys)
		}
	}
}
