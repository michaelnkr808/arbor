package agentsview

import (
	"errors"
	"reflect"
	"testing"
)

func TestBackgroundCommandsAnswersThroughTheReader(t *testing.T) {
	s, _, _, _ := newState(t)
	old := backgroundCommandsOf
	defer func() { backgroundCommandsOf = old }()
	backgroundCommandsOf = func(pid int) ([]string, error) {
		if pid == 7 {
			return []string{"sleep"}, nil
		}
		return nil, errors.New("gone")
	}
	if names, why := s.BackgroundCommands(7); why != "" || !reflect.DeepEqual(names, []string{"sleep"}) {
		t.Errorf("got %v %q", names, why)
	}
	if _, why := s.BackgroundCommands(8); why == "" {
		t.Error("an unreadable process gave no reason")
	}
}
