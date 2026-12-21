package agentsview

// ReadArgv is a process's exact argument list, as :restart reads it
// (argv_darwin.go, argv_other.go). arbor setup reads it to say which launch
// options a session it would move could carry over.
func ReadArgv(pid int) ([]string, error) { return readArgv(pid) }
