// Package requester carries who sent the current request, and from where, to audit entries that are written below the
// handlers.
package requester

import "context"

type ctxKey struct{}

type Requester struct {
	UserID    int64
	IP        string
	UserAgent string
}

func With(ctx context.Context, r Requester) context.Context {
	return context.WithValue(ctx, ctxKey{}, r)
}

func WithUser(ctx context.Context, userID int64) context.Context {
	r, ok := ctx.Value(ctxKey{}).(Requester)
	if !ok {
		return ctx
	}
	r.UserID = userID
	return With(ctx, r)
}

// For returns nothing when somebody else sent the request: a check that passes in one person's request can merge what
// another armed. Actor 0 has no account, such as a deploy key.
func For(ctx context.Context, actorID int64) Requester {
	r, _ := ctx.Value(ctxKey{}).(Requester)
	if actorID != 0 && r.UserID != actorID {
		return Requester{}
	}
	return r
}
