package tmuxdesk

func ProcessArgv(pid int) ([]string, error) { return readArgv(pid) }
