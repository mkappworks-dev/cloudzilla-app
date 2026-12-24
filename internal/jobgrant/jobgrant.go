// Package jobgrant carries what a Workflow token may do through a request context. The grant names the one user it
// speaks for, the actions bot, so a permission check run for anyone else in the same request is unchanged, and the bot
// has no access at all without one.
package jobgrant

import "context"

const TokenPrefix = "czw_"

type Level string

const (
	None  Level = "none"
	Read  Level = "read"
	Write Level = "write"
)

const (
	Contents     = "contents"
	Issues       = "issues"
	PullRequests = "pull-requests"
	Statuses     = "statuses"
	Actions      = "actions"
	Packages     = "packages"
)

type Permissions map[string]Level

func (p Permissions) CanRead(name string) bool  { return p[name] == Read || p[name] == Write }
func (p Permissions) CanWrite(name string) bool { return p[name] == Write }

func (p Permissions) CapAtRead() Permissions {
	out := make(Permissions, len(p))
	for name, l := range p {
		if l == Write {
			l = Read
		}
		out[name] = l
	}
	return out
}

type Grant struct {
	JobID     int64
	RepoID    int64
	OwnerName string
	RepoName  string
	SHA       string
	BotID     int64
	BotName   string
	// RepoReadable is false for a fork pull request's Run whose author can no longer read the repository.
	RepoReadable bool
	Permissions  Permissions
}

// Access is what the request's route admits in the Job's own repository.
type Access int

const (
	AccessNone Access = iota
	AccessRead
	AccessWrite
)

type ctxKey struct{}

type state struct {
	grant  Grant
	access Access
}

func With(ctx context.Context, g Grant, access Access) context.Context {
	if !g.RepoReadable {
		access = AccessNone
	}
	return context.WithValue(ctx, ctxKey{}, state{grant: g, access: access})
}

// For returns the grant userID acts under, nil for anyone but the bot.
func For(ctx context.Context, userID int64) *Grant {
	st, ok := ctx.Value(ctxKey{}).(state)
	if !ok || userID == 0 || st.grant.BotID != userID {
		return nil
	}
	return &st.grant
}

// Present reports whether the request carries a Workflow token.
func Present(ctx context.Context) bool {
	_, ok := ctx.Value(ctxKey{}).(state)
	return ok
}

func CanRead(ctx context.Context, repoID, userID int64) bool {
	return admits(ctx, repoID, userID, AccessRead)
}

func CanWrite(ctx context.Context, repoID, userID int64) bool {
	return admits(ctx, repoID, userID, AccessWrite)
}

func admits(ctx context.Context, repoID, userID int64, need Access) bool {
	g := For(ctx, userID)
	return g != nil && g.RepoID == repoID && ctx.Value(ctxKey{}).(state).access >= need
}
