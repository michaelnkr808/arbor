package tmuxdesk

import (
	"context"
	"strings"
)

type linesOnlyKey struct{}

func WithLinesOnly(ctx context.Context, promptFile string) context.Context {
	return context.WithValue(ctx, linesOnlyKey{}, promptFile)
}

func LinesOnly(ctx context.Context) string {
	path, _ := ctx.Value(linesOnlyKey{}).(string)
	return path
}

func (o StartOptions) onlyLines(ctx context.Context) bool {
	return o.PromptFile != "" && o.PromptFile == LinesOnly(ctx)
}

func (o StartOptions) bareOpenCode() bool {
	return o.PromptFile == "" && o.Model == "" && len(o.mcpOpenCode()) == 0 && len(o.helperOpenCode()) == 0
}

func noteLines(name, why string) {
	noteMCP(name + " starts without the lines about its project: " + why)
}

func (d *Desk) programFor(ctx context.Context, o *StartOptions) (string, string, error) {
	bare := *o
	path, written, err := d.programWritten(o)
	if err == nil || !bare.onlyLines(ctx) {
		return path, written, err
	}
	bare.PromptFile = ""
	path, written, without := d.programWritten(&bare)
	if without != nil {
		return "", "", without
	}
	noteLines(o.Name, err.Error())
	*o = bare
	return path, written, nil
}

func (o StartOptions) linesRefused(ctx context.Context, err error) (StartOptions, bool) {
	if !o.onlyLines(ctx) || o.openCodeConfig == "" || !StartedNothing(err) || !strings.Contains(err.Error(), "unknown option") {
		return o, false
	}
	o.PromptFile = ""
	if !o.bareOpenCode() {
		return o, false
	}
	noteLines(o.Name, "they need tmux 3.2 or later, which can hand a session its own variables (new-session -e)")
	o.openCodeConfig = ""
	return o, true
}
