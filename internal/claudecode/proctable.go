package claudecode

import "errors"

// ProcessCommands is the command line of every process, from the same
// process table BackgroundCommands reads ("ps -A", which lists every process
// on macOS and on Linux alike, session leaders such as a program in a tmux
// pane included). An error means the table could not be read whole.
func ProcessCommands() ([]string, error) {
	text, err := psTable()
	if err != nil {
		return nil, err
	}
	procs := parsePSTable(text)
	if len(procs) == 0 {
		return nil, errors.New("ps listed no process")
	}
	out := make([]string, 0, len(procs))
	for _, p := range procs {
		out = append(out, p.command)
	}
	return out, nil
}
