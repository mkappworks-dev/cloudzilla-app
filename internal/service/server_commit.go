package service

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
)

// The committer is the instance, never the acting user, who stays the author (ADR 0002).
type serverCommitter struct {
	signer *InstanceSigner
	host   string
}

func newServerCommitter(signer *InstanceSigner, baseURL string) serverCommitter {
	return serverCommitter{signer: signer, host: noreplyHostFromBaseURL(baseURL)}
}

func (c serverCommitter) identity(when time.Time) object.Signature {
	host := c.host
	if host == "" {
		host = defaultNoreplyHost
	}
	return object.Signature{Name: instanceSignerName, Email: "noreply@" + host, When: when}
}

// Keeps a sealed-under-another-key instance key from logging on every server-made commit.
var undecryptableWarned atomic.Bool

func noteInstanceKeyOutcome(err error) {
	if !errors.Is(err, secretbox.ErrUndecryptable) {
		undecryptableWarned.Store(false)
		return
	}
	if undecryptableWarned.CompareAndSwap(false, true) {
		slog.Warn("instance signing key is sealed under another security.secret_key; committing unsigned")
	}
}

// Without a usable key the commit is stored unsigned, so a missing or foreign security.secret_key never blocks a merge
// or an edit.
func (c serverCommitter) store(ctx context.Context, st storer.EncodedObjectStorer, commit *object.Commit) (plumbing.Hash, error) {
	return c.write(ctx, st, commit, c.signer != nil)
}

// storeUnsigned is store for a copy of a commit nobody vouched for, which a signature would make read as verified.
func (c serverCommitter) storeUnsigned(ctx context.Context, st storer.EncodedObjectStorer, commit *object.Commit) (plumbing.Hash, error) {
	return c.write(ctx, st, commit, false)
}

func (c serverCommitter) write(ctx context.Context, st storer.EncodedObjectStorer, commit *object.Commit, sign bool) (plumbing.Hash, error) {
	commit.Committer = c.identity(commit.Author.When)
	commit.PGPSignature = ""
	if sign {
		payload, err := signedPayload(commit)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		sig, err := c.signer.Sign(ctx, payload)
		noteInstanceKeyOutcome(err)
		switch {
		case err == nil:
			commit.PGPSignature = sig
		case errors.Is(err, ErrNoSecretKey):
		case errors.Is(err, secretbox.ErrUndecryptable):
		default:
			return plumbing.ZeroHash, err
		}
	}
	obj := st.NewEncodedObject()
	if err := commit.Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return st.SetEncodedObject(obj)
}
