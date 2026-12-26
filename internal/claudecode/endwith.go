package claudecode

func EndWith(pid int, sessions []int, service func(command string) bool) ([]int, error) {
	text, err := psTable()
	if err != nil {
		return nil, err
	}
	procs := map[int]psProc{}
	for _, p := range parsePSTable(text) {
		procs[p.pid] = p
	}
	own, ok := procs[pid]
	if !ok {
		return nil, nil
	}
	var out []int
	for _, s := range sessions {
		for p, steps := procs[s], 0; p.pid > 1 && steps < len(procs); p, steps = procs[p.ppid], steps+1 {
			if p.pgid == own.pgid && service(p.command) {
				out = append(out, s)
				break
			}
		}
	}
	return out, nil
}
