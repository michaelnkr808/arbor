package programs

import "strings"

type Launched struct {
	Model, Effort string
	Skip          bool
}

func (k Kind) LaunchedWith(argv []string) Launched {
	l, out := k.Launch(), Launched{}
	for i, w := range argv {
		if w == "--" {
			break
		}
		if skip := k.SkipFlag(); skip != "" && w == skip {
			out.Skip = true
		}
		if i+1 == len(argv) {
			break
		}
		next := argv[i+1]
		if l.ModelFlag != "" && w == l.ModelFlag {
			out.Model = next
		}
		if effort, ok := strings.CutPrefix(next, l.EffortPrefix); ok && l.EffortFlag != "" && w == l.EffortFlag {
			out.Effort = effort
		}
	}
	return out
}
