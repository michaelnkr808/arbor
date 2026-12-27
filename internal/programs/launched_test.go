package programs

import "testing"

func TestTheWordsOfAStartSayWhatEachProgramWasStartedWith(t *testing.T) {
	for _, k := range All() {
		t.Run(k.Name, func(t *testing.T) {
			l, want := k.Launch(), Launched{}
			argv := []string{k.Program}
			if l.ModelFlag != "" {
				argv, want.Model = append(argv, l.ModelFlag, "some-model"), "some-model"
			}
			if l.EffortFlag != "" {
				argv, want.Effort = append(argv, l.EffortFlag, l.EffortPrefix+"high"), "high"
			}
			if skip := k.SkipFlag(); skip != "" {
				argv, want.Skip = append(argv, skip), true
			}
			if got := k.LaunchedWith(argv); got != want {
				t.Errorf("%v read as %+v, want %+v", argv, got, want)
			}
			if got := k.LaunchedWith(append([]string{k.Program, "--"}, argv[1:]...)); got != (Launched{}) {
				t.Errorf("a message that looks like flags was read as %+v", got)
			}
			if got := k.LaunchedWith([]string{k.Program}); got != (Launched{}) {
				t.Errorf("a plain start was read as %+v", got)
			}
		})
	}
}
