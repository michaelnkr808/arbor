package claudecode

import (
	"reflect"
	"strings"
	"testing"
)

func TestBackgroundCommandsServedLooksUnderTheProgramsOwnServer(t *testing.T) {
	const agent = "71000     1 71000 01:00:00 /opt/bin/opencode --standalone\n"
	const server = "71100 71000 71100 12:00 /opt/cellar/opencode serve --stdio --port 0\n"
	isServer := func(_, line string) bool { return line == "/opt/cellar/opencode serve --stdio --port 0" }
	for name, tc := range map[string]struct {
		children string
		server   func(string, string) bool
		want     []string
	}{
		"only its server":                      {children: server, server: isServer},
		"a sleep under its server":             {children: server + "71200 71100 71200 11:00 sleep 600\n", server: isServer, want: []string{"sleep"}},
		"a dev server under its server":        {children: server + "71200 71100 71200 11:00 sh -c npm run dev\n71201 71200 71200 11:00 node dev.js\n", server: isServer, want: []string{"node"}},
		"a child in the server's own group":    {children: server + "71200 71100 71100 11:00 helper\n", server: isServer},
		"a sleep beside its server":            {children: server + "71300 71000 71300 11:00 sleep 600\n", server: isServer, want: []string{"sleep"}},
		"no server known":                      {children: server, want: []string{"opencode"}},
		"another child that is not its server": {children: "71100 71000 71100 12:00 /opt/cellar/opencode run hi\n", server: isServer, want: []string{"opencode"}},
	} {
		t.Run(name, func(t *testing.T) {
			table := "    1     0     1 10-00:00:00 /sbin/launchd\n" + agent + tc.children
			t.Cleanup(SetProcessTable(func() (string, error) { return table, nil }))
			got, err := BackgroundCommandsServed(71000, tc.server)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestBackgroundCommandsServedReadsAgainWhenOnlyAYoungCommandRunsUnderTheServer(t *testing.T) {
	was := secondLookAfter
	secondLookAfter = 0
	t.Cleanup(func() { secondLookAfter = was })
	reads := 0
	t.Cleanup(SetProcessTable(func() (string, error) {
		reads++
		table := "71000     1 71000 01:00:00 /opt/bin/opencode --standalone\n71100 71000 71100 12:00 /opt/cellar/opencode serve --stdio --port 0\n"
		if reads == 1 {
			table += "71200 71100 71200 00:01 gh pr view\n"
		}
		return table, nil
	}))
	got, err := BackgroundCommandsServed(71000, func(_, line string) bool { return strings.HasSuffix(line, " serve --stdio --port 0") })
	if err != nil || len(got) != 0 || reads != 2 {
		t.Errorf("got %v, %v after %d reads; want none after 2", got, err, reads)
	}
}

func TestBackgroundCommandsServedLooksUnderAHelperOfTheServer(t *testing.T) {
	const table = "71000     1 71000 01:00:00 /opt/bin/opencode --standalone\n" +
		"71100 71000 71100 12:00 /opt/cellar/opencode serve --stdio --port 0\n" +
		"71200 71100 71200 11:00 /c/opencode-pty daemon\n" +
		"71300 71200 71300 10:00 sleep 30\n"
	t.Cleanup(SetProcessTable(func() (string, error) { return table, nil }))
	var asked []string
	helper := func(parent, line string) bool {
		asked = append(asked, parent+" > "+line)
		return line == "/opt/cellar/opencode serve --stdio --port 0" || parent == "/opt/cellar/opencode serve --stdio --port 0" && line == "/c/opencode-pty daemon"
	}
	got, err := BackgroundCommandsServed(71000, helper)
	if err != nil || !reflect.DeepEqual(got, []string{"sleep"}) {
		t.Errorf("got %v, %v; want sleep", got, err)
	}
	want := []string{"/opt/bin/opencode --standalone > /opt/cellar/opencode serve --stdio --port 0", "/opt/cellar/opencode serve --stdio --port 0 > /c/opencode-pty daemon", "/c/opencode-pty daemon > sleep 30"}
	if !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q", asked)
	}
}
