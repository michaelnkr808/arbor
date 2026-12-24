package tmuxdesk

import (
	"fmt"
	"slices"
)

func WithFirstTurn(o StartOptions, text string) (StartOptions, error) {
	if text == "" {
		return o, nil
	}
	k := startKind(o.Program)
	words := k.Launch().FirstTurn
	if len(words) == 0 {
		return o, fmt.Errorf("Arbor knows no way to give %s a first message with its start", k.Name)
	}
	o.Args = slices.Concat(o.Args, words, []string{text})
	return o, nil
}

func splitFirstTurn(o StartOptions) (args, turn []string) {
	words := startKind(o.Program).Launch().FirstTurn
	at := len(o.Args) - len(words) - 1
	if len(words) == 0 || at < 0 || !slices.Equal(o.Args[at:at+len(words)], words) {
		return o.Args, nil
	}
	return o.Args[:at:at], o.Args[at:]
}

func takeFirstTurn(o *StartOptions) ([]string, error) {
	args, turn := splitFirstTurn(*o)
	if len(turn) == 0 {
		return nil, nil
	}
	if o.Fork != nil || o.Resume != "" {
		return nil, fmt.Errorf("a first message goes only with the start of a new conversation")
	}
	n := len(turn) - 1
	text, err := CheckInstruction(turn[n])
	if err != nil {
		return nil, fmt.Errorf("the first message can't be given: %w", err)
	}
	o.Args = args
	return append(slices.Clone(turn[:n]), text), nil
}
