package tracking

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/tree"
)

type handoverKey struct{}

type handoverOwed struct {
	tree.Handover
	told *bool
}

func WithHandover(ctx context.Context, h *tree.Handover, told *bool) context.Context {
	if h == nil || h.Text == "" {
		return ctx
	}
	return context.WithValue(ctx, handoverKey{}, handoverOwed{*h, told})
}

func HandoverIn(ctx context.Context) tree.Handover {
	owed, _ := ctx.Value(handoverKey{}).(handoverOwed)
	return owed.Handover
}

func HandoverTold(ctx context.Context) {
	if owed, _ := ctx.Value(handoverKey{}).(handoverOwed); owed.told != nil {
		*owed.told = true
	}
}

func KeepHandover(n *tree.Node, conv, text string) {
	if n.Handover = nil; text != "" {
		n.Handover = &tree.Handover{Conv: conv, Text: text}
	}
}

func HandoverMoved(n *tree.Node, told bool, conv string) {
	switch {
	case n.Handover == nil:
	case told:
		KeepHandover(n, conv, n.Handover.Text)
	default:
		n.Handover = nil
	}
}

func ToldWords(told bool) string {
	if !told {
		return ""
	}
	return ", and was told again where its last conversation left off"
}
