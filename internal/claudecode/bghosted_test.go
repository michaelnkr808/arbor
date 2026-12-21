package claudecode

import (
	"reflect"
	"testing"
)

func TestBackgroundCommandsHostedReadsUnderEveryProcessOfTheHostsGroup(t *testing.T) {
	const agent = " 3069  3066  3066 01:00 /opt/homebrew/bin/grok\n"
	const host = " 3645  3069  3645 01:00 /bin/sh -c supervisor\n" +
		" 3653  3645  3645 01:00 /h/node host.cjs\n" +
		" 3656  3645  3645 01:00 /bin/sh -c watcher\n" +
		" 3659  3656  3645 01:00 cat\n"
	isHost := func(parent, line string) bool {
		return parent == "/opt/homebrew/bin/grok" && line == "/bin/sh -c supervisor"
	}
	for name, tc := range map[string]struct {
		children string
		want     []string
	}{
		"only its host":                    {children: host},
		"a shell command under its node":   {children: host + "21201  3653 21201 00:30 /bin/zsh -c read\n21225 21201 21201 00:30 sleep 30\n", want: []string{"sleep"}},
		"a command beside its host":        {children: host + " 6000  3069  6000 00:30 sleep 600\n", want: []string{"sleep"}},
		"a child of the watcher elsewhere": {children: host + " 7000  3659  7000 00:30 npm run dev\n", want: []string{"npm"}},
	} {
		t.Run(name, func(t *testing.T) {
			table := "    1     0     1 10-00:00:00 /sbin/launchd\n" + agent + tc.children
			t.Cleanup(SetProcessTable(func() (string, error) { return table, nil }))
			got, err := BackgroundCommandsHosted(3069, isHost)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, %v; want %v", got, err, tc.want)
			}
			if served, _ := BackgroundCommandsServed(3069, isHost); name == "a shell command under its node" && len(served) != 0 {
				t.Errorf("served read under the node: %v", served)
			}
		})
	}
}
