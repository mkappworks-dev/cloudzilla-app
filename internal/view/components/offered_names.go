package components

import (
	"context"
	"slices"
)

type offeredNamesCtxKey struct{}

func WithOfferedNames(ctx context.Context, names []string) context.Context {
	if len(names) == 0 {
		return ctx
	}
	return context.WithValue(ctx, offeredNamesCtxKey{}, names)
}

func offeredToViewer(ctx context.Context, name string) bool {
	names, _ := ctx.Value(offeredNamesCtxKey{}).([]string)
	return slices.Contains(names, name)
}
