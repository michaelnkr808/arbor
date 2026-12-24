package agentsview

import "context"

type firstTurnKey struct{}

func WithFirstTurn(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, firstTurnKey{}, text)
}

func firstTurnIn(ctx context.Context) string {
	text, _ := ctx.Value(firstTurnKey{}).(string)
	return text
}

type startCutKey struct{}

func WithStartCut(ctx context.Context, to *string) context.Context {
	return context.WithValue(ctx, startCutKey{}, to)
}

func tellStartCut(ctx context.Context, cut string) {
	if to, _ := ctx.Value(startCutKey{}).(*string); to != nil {
		*to = cut
	}
}
