// Package jobgrant carries what a Workflow token may do through a request context. The grant names the one user it
// speaks for, the actions bot, so a permission check run for anyone else in the same request is unchanged, and the bot
// has no access at all without one.
package jobgrant

import (
	"context"
	"strings"
)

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

var Names = []string{Contents, Issues, PullRequests, Statuses, Actions, Packages}

type Permissions map[string]Level

func (p Permissions) CanRead(name string) bool  { return p[name] == Read || p[name] == Write }
func (p Permissions) CanWrite(name string) bool { return p[name] == Write }

func All(l Level) Permissions {
	out := make(Permissions, len(Names))
	for _, name := range Names {
		out[name] = l
	}
	return out
}

// Default is what a Workflow with no permissions key gets.
func Default() Permissions { return Permissions{Contents: Read, Packages: Read} }

// Effective is what a token may do: what the Workflow asked for, lowered by each ceiling and never raised. A nil asked is
// a Workflow that did not say.
func Effective(asked Permissions, ceilings ...Permissions) Permissions {
	if asked == nil {
		asked = Default()
	}
	out := Permissions{}
	for _, name := range Names {
		l := asked[name]
		for _, c := range ceilings {
			if rank(c[name]) < rank(l) {
				l = c[name]
			}
		}
		if rank(l) > 0 {
			out[name] = l
		}
	}
	return out
}

func rank(l Level) int {
	switch l {
	case Read:
		return 1
	case Write:
		return 2
	}
	return 0
}

func (p Permissions) String() string {
	var parts []string
	for _, name := range Names {
		if p.CanRead(name) {
			parts = append(parts, name+": "+string(p[name]))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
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
