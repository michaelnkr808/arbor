package agentops

import (
	"fmt"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func startSaysItself(err error) bool {
	_, runs := tmuxdesk.RunsIn(err)
	return runs || tmuxdesk.StartUnsure(err)
}

func startNotice(not, name string, err error, most int, tail string) string {
	text := common.CleanLine(err.Error(), most)
	switch {
	case tmuxdesk.StartUnsure(err):
		return name + ": " + text
	case startSaysItself(err):
		return not + " " + name + ": " + text
	}
	return not + " " + name + ": " + text + tail
}

func checkStarts(host Host) error {
	ws := host.Workspace()
	if ws == nil {
		return nil
	}
	if err := ws.CanNoteStart(); err != nil {
		return fmt.Errorf("%w, so nothing was stopped", err)
	}
	return nil
}
