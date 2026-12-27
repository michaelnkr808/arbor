package agentops

import "strings"

const (
	WasStopped = "was stopped"
	WasClosed  = "was closed"
)

type stopResult int

const (
	stopFoundEnded stopResult = iota
	stopStopped
	stopClosed
)

func stopResultOf(answer string) stopResult {
	switch {
	case strings.HasPrefix(answer, WasStopped):
		return stopStopped
	case strings.HasPrefix(answer, WasClosed):
		return stopClosed
	}
	return stopFoundEnded
}
