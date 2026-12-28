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

func Default() Permissions { return Permissions{Contents: Read, Packages: Read} }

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
	// The Invite lists of the Job's Run.
	Lists        []int64
	BotID        int64
	BotName      string
	RepoReadable bool
	Permissions  Permissions
}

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

func For(ctx context.Context, userID int64) *Grant {
	st, ok := ctx.Value(ctxKey{}).(state)
	if !ok || userID == 0 || st.grant.BotID != userID {
		return nil
	}
	return &st.grant
}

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
