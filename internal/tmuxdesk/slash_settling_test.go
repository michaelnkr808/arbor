package tmuxdesk

import (
	"context"
	"errors"
	"testing"
)

func TestSlashCommandWaitsForAScreenThatIsStillSettling(t *testing.T) {
	halfDrawn := slashTranscript + "  Interrupted\n"
	suggestion := slashTranscript + "❯ /close\n" + slashRule + "\n❯ \x1b[2mtry the tests again\x1b[0m\n" + slashRule + "\n"
	for name, c := range map[string]struct {
		screens []string
		enters  int
	}{
		"no box right after Enter":        {[]string{claudeIdle, slashMenu, halfDrawn, slashRunning}, 1},
		"no box, then an empty one":       {[]string{claudeIdle, slashMenu, halfDrawn, halfDrawn, claudeIdle}, 1},
		"the menu drawn a moment longer":  {[]string{claudeIdle, slashMenu, slashMenu, slashCompleted}, 2},
		"a grey suggestion in the box":    {[]string{claudeIdle, slashMenu, suggestion}, 1},
		"no box right after the keys":     {[]string{claudeIdle, halfDrawn, slashMenu, slashRunning}, 1},
		"the keys show a moment too late": {[]string{claudeIdle, claudeIdle, typedIdle("/close")}, 1},
	} {
		d, log := answerDesk(t, c.screens...)
		if err := d.SlashCommand(context.Background(), agTarget, "/close"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		commands, enters := 0, 0
		for _, call := range typed(t, log) {
			if call[len(call)-1] == "Enter" {
				enters++
			} else {
				commands++
			}
		}
		if commands != 1 || enters != c.enters {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
}

func TestSlashCommandSaysWhetherEnterWasPressed(t *testing.T) {
	halfDrawn := slashTranscript + "  Interrupted\n"
	for name, c := range map[string]struct {
		screens []string
		pressed bool
	}{
		"the box never comes back after Enter": {[]string{claudeIdle, slashMenu, halfDrawn}, true},
		"the menu stays after Enter":           {[]string{claudeIdle, slashMenu}, true},
		"a question comes up after Enter":      {[]string{claudeIdle, slashMenu, claudeBashPrompt, slashCompleted}, true},
		"the box is never seen":                {[]string{claudeIdle, halfDrawn}, false},
		"a question comes up before Enter":     {[]string{claudeIdle, claudeBashPrompt, typedIdle("/close")}, false},
		"someone else's words in the box":      {[]string{claudeIdle, typedIdle("hello/close")}, false},
	} {
		d, log := answerDesk(t, c.screens...)
		err := d.SlashCommand(context.Background(), agTarget, "/close")
		if !errors.Is(err, ErrScreenChanged) || !errors.Is(err, ErrPasteTried) || errors.Is(err, ErrEnterPressed) != c.pressed || errors.Is(err, ErrLeftInBox) == c.pressed {
			t.Errorf("%s: err = %v", name, err)
		}
		enters := 0
		for _, call := range typed(t, log) {
			if call[len(call)-1] == "Enter" {
				enters++
			}
		}
		if (enters == 1) != c.pressed || enters > 1 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
}
