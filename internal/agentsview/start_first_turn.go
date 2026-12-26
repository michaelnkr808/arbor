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

type handoverKey struct{}

func WithHandover(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, handoverKey{}, text)
}

func HandoverIn(ctx context.Context) string {
	text, _ := ctx.Value(handoverKey{}).(string)
	return text
}

type identityLostKey struct{}

func WithIdentityLost(ctx context.Context) context.Context {
	return context.WithValue(ctx, identityLostKey{}, true)
}

func identityLostIn(ctx context.Context) bool {
	lost, _ := ctx.Value(identityLostKey{}).(bool)
	return lost
}

type skipKey struct{}

func WithSkip(ctx context.Context, skip bool) context.Context {
	return context.WithValue(ctx, skipKey{}, skip)
}

func skipIn(ctx context.Context) bool {
	skip, _ := ctx.Value(skipKey{}).(bool)
	return skip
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
