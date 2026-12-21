package tmuxdesk

import (
	"context"
	"slices"
	"testing"
)

func TestAGrokBuildIdentityPromptIsTheLastLaunchArgument(t *testing.T) {
	for skip, want := range map[bool][]string{
		false: {"--rules=You are Gx; read the brief. update first"},
		true:  {"--always-approve", "--rules=You are Gx; read the brief. update first"},
	} {
		d, log, stand := grokDesk(t)
		o := StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SkipPermissions: skip, Args: []string{"You are Gx; read the brief. update first"}}
		if _, err := d.Start(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		args := newSession(t, log)
		at := slices.Index(args, stand)
		if at < 0 || !slices.Equal(args[at+1:], want) {
			t.Errorf("skip %v: args %q", skip, args)
		}
		if !slices.Contains(unsets(args), "XAI_API_KEY") {
			t.Errorf("skip %v: the key is kept: %q", skip, args)
		}
	}
}

func TestAPromptArgumentIsOnlyForAProgramThatTakesOne(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Args: []string{"hello"}}); err == nil {
		t.Error("OpenCode took a prompt argument")
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("reached tmux: %q", got)
	}
}
