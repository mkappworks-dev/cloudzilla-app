package gittransport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
)

var (
	ErrMissingObjects  = errors.New("missing necessary objects")
	ErrNonCommitBranch = errors.New("trying to write non-commit object to branch")
	ErrFoldersTooDeep  = errors.New("folders are nested more than 4096 levels deep")
	ErrRefUpdateFailed = errors.New("failed to update ref")
	ErrUnpackFailed    = errors.New("failed to store pushed objects")
)

// Hooks are all optional.
type Hooks struct {
	Vet func(*packp.Command) error
	// Settled hears of each command Vet accepted, once its ref moved or failed to.
	Settled func(cmd *packp.Command, moved bool)
	// Abandoned hears of an accepted command whose move panicked, so that whether the ref moved isn't known.
	Abandoned func(cmd *packp.Command)
	// SeesCommit limits a client to the commits it accepts and to what the storer's refs reach. The storer then has to
	// leave out the refs this client can't see.
	SeesCommit func(plumbing.Hash) (bool, error)
	Limits     PackLimits
	// Where a pushed pack waits until it has been checked. Empty means the system's temporary directory.
	PackDir string
}

// NewServer is go-git's git server over s, serving every endpoint. Its
// receive-pack checks and stores the pack itself, then applies a ref update
// only if s holds everything its new value reaches (a commit, for a branch),
// Vet accepts it, and the ref still holds the old value the client pushed from.
// A refused ref is reported in the status with its reason, and the rest of the
// push still applies.
func NewServer(s storer.Storer, hooks Hooks) transport.Transport {
	return casServer{Transport: server.NewServer(loader{HideServerRefs(s)}), s: s, hooks: hooks}
}

type loader struct{ s storer.Storer }

func (l loader) Load(*transport.Endpoint) (storer.Storer, error) { return l.s, nil }

type casServer struct {
	transport.Transport
	s     storer.Storer
	hooks Hooks
}

func (c casServer) NewUploadPackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	sess, err := c.Transport.NewUploadPackSession(ep, auth)
	if err != nil || c.hooks.SeesCommit == nil {
		return sess, err
	}
	return limitedUpload{UploadPackSession: sess, seen: newVisibility(c.s, c.hooks.SeesCommit)}, nil
}

func (c casServer) NewReceivePackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.ReceivePackSession, error) {
	s := WrapForReceive(c.s)
	st := &casStorer{Storer: s, hooks: c.hooks, conn: newConnectivity(s)}
	if c.hooks.SeesCommit != nil {
		st.conn.limit = newVisibility(s, c.hooks.SeesCommit)
	}
	sess, err := server.NewServer(loader{HideServerRefs(st)}).NewReceivePackSession(ep, auth)
	if err != nil {
		return nil, err
	}
	return casSession{ReceivePackSession: sess, st: st}, nil
}

type casSession struct {
	transport.ReceivePackSession
	st *casStorer
}

func (c casSession) AdvertisedReferences() (*packp.AdvRefs, error) {
	return c.AdvertisedReferencesContext(context.Background())
}

func (c casSession) AdvertisedReferencesContext(ctx context.Context) (*packp.AdvRefs, error) {
	ar, err := c.ReceivePackSession.AdvertisedReferencesContext(ctx)
	if err != nil {
		return nil, err
	}
	// A copy, because go-git keeps the list to check a request against, and it knows neither capability.
	caps := capability.NewList()
	if err := caps.Decode([]byte(ar.Capabilities.String())); err != nil {
		return nil, err
	}
	for _, extra := range ownCapabilities {
		if err := caps.Set(extra); err != nil {
			return nil, err
		}
	}
	ar.Capabilities = caps
	return ar, nil
}

// ReceivePack always returns the report status, so callers can tell which refs
// applied; they send it only if req asks for report-status.
func (c casSession) ReceivePack(ctx context.Context, req *packp.ReferenceUpdateRequest) (*packp.ReportStatus, error) {
	c.st.expect(req.Commands)
	// git sends no pack when every command is a delete, but Decode always sets
	// Packfile and go-git parses it: an HTTP body ends there ("empty packfile"),
	// and an SSH client keeps the stream open until it reads the status.
	if deleteOnly(req.Commands) && req.Packfile != nil {
		_ = req.Packfile.Close()
		req.Packfile = nil
	}
	for _, own := range ownCapabilities {
		if req.Capabilities.Supports(own) {
			req.Capabilities.Delete(own)
			defer func() { _ = req.Capabilities.Set(own) }()
		}
	}
	if !req.Capabilities.Supports(capability.ReportStatus) {
		_ = req.Capabilities.Set(capability.ReportStatus)
		defer req.Capabilities.Delete(capability.ReportStatus)
	}
	if req.Packfile != nil {
		err := receivePack(ctx, c.st, req.Packfile, c.st.hooks.PackDir, c.st.hooks.Limits)
		_ = req.Packfile.Close()
		req.Packfile = nil
		if err != nil {
			return refusedPack(req.Commands, err)
		}
	}
	status, err := c.ReceivePackSession.ReceivePack(ctx, req)
	if status == nil {
		return nil, err
	}
	if status.UnpackStatus == "ok" {
		// go-git also returns the first refused ref as an error, though the pack
		// and the other refs landed and status reports each ref.
		err = nil
	}
	return status, err
}

func refusedPack(cmds []*packp.Command, err error) (*packp.ReportStatus, error) {
	if !isPackError(err) {
		// The pusher is told the unpack error's text, and an error
		// storing the pushed objects names paths on the server.
		slog.Error("gittransport: unpack failed", "error", err)
		err = ErrUnpackFailed
	}
	status := packp.NewReportStatus()
	status.UnpackStatus = err.Error()
	for _, cmd := range cmds {
		status.CommandStatuses = append(status.CommandStatuses, &packp.CommandStatus{ReferenceName: cmd.Name, Status: "unpacker error"})
	}
	return status, err
}

// isPackError reports whether err faults the pushed pack itself, which the
// pusher sent and may be told about.
func isPackError(err error) bool {
	var packErr *packfile.Error
	var limitErr *PackLimitError
	var noRoom *NoRoomError
	return errors.As(err, &packErr) ||
		errors.As(err, &noRoom) ||
		errors.As(err, &limitErr) ||
		errors.Is(err, packfile.ErrMalformedPackFile) ||
		errors.Is(err, packfile.ErrReferenceDeltaNotFound) ||
		errors.Is(err, packfile.ErrInvalidDelta) ||
		errors.Is(err, packfile.ErrDeltaCmd) ||
		errors.Is(err, plumbing.ErrObjectNotFound) ||
		errors.Is(err, ErrPackTooLarge)
}

func deleteOnly(cmds []*packp.Command) bool {
	for _, cmd := range cmds {
		if cmd.Action() != packp.Delete {
			return false
		}
	}
	return true
}

// casStorer vets receive-pack's ref writes and turns them into
// compare-and-swaps. go-git writes each pushed ref without comparing it to the
// command's old value, so a ref that moved after the client read it would be
// silently overwritten. go-git writes refs only after storing the pack, so vet
// can read the pushed objects.
type casStorer struct {
	storer.Storer
	hooks Hooks
	old   map[plumbing.ReferenceName]plumbing.Hash
	conn  *connectivity
}

func (c *casStorer) expect(cmds []*packp.Command) {
	c.old = make(map[plumbing.ReferenceName]plumbing.Hash, len(cmds))
	for _, cmd := range cmds {
		c.old[cmd.Name] = cmd.Old
	}
}

func (c *casStorer) SetEncodedObject(obj plumbing.EncodedObject) (plumbing.Hash, error) {
	h, err := c.Storer.SetEncodedObject(obj)
	if err == nil {
		c.sent(h, obj.Type())
	}
	return h, err
}

func (c *casStorer) sent(h plumbing.Hash, typ plumbing.ObjectType) {
	if typ == plumbing.CommitObject {
		c.conn.pushed[h] = struct{}{}
	}
	if c.conn.limit != nil {
		c.conn.limit.found[h] = struct{}{}
	}
}

// A thin pack's delta bases are read through here. A base the client can't see would hand over its
// content: a delta that copies all of it makes an object the client named and can fetch.
func (c *casStorer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	obj, err := c.Storer.EncodedObject(t, h)
	if err != nil || c.conn.limit == nil {
		return obj, err
	}
	if err := c.conn.limit.require(obj); err != nil {
		return nil, err
	}
	return obj, nil
}

// requireFile answers as EncodedObject does for a file the client can't see, without reading it.
func (c *casStorer) requireFile(h plumbing.Hash) error {
	return c.conn.limit.require(&packedObject{e: packEntry{hash: h, typ: plumbing.BlobObject}})
}

func (c *casStorer) SetReference(ref *plumbing.Reference) error {
	return c.move(ref.Name(), ref.Hash())
}

func (c *casStorer) RemoveReference(name plumbing.ReferenceName) error {
	return c.move(name, plumbing.ZeroHash)
}

func (c *casStorer) move(name plumbing.ReferenceName, to plumbing.Hash) error {
	if !to.IsZero() {
		switch err := c.accept(name, to); {
		case errors.Is(err, plumbing.ErrObjectNotFound):
			return ErrMissingObjects
		case errors.Is(err, ErrNonCommitBranch), errors.Is(err, ErrFoldersTooDeep):
			return err
		case err != nil:
			return refUpdateFailed(name, err)
		}
	}
	cmd := &packp.Command{Name: name, Old: c.old[name], New: to}
	if c.hooks.Vet != nil {
		if err := c.hooks.Vet(cmd); err != nil {
			return err
		}
	}
	returned := false
	defer func() {
		if !returned && c.hooks.Abandoned != nil {
			c.hooks.Abandoned(cmd)
		}
	}()
	err := gitref.Move(c.Storer, name, cmd.Old, cmd.New)
	returned = true
	if c.hooks.Settled != nil {
		c.hooks.Settled(cmd, err == nil)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gitref.ErrMoved):
		return fmt.Errorf("%w; fetch and push again", err)
	default:
		return refUpdateFailed(name, err)
	}
}

func (c *casStorer) accept(name plumbing.ReferenceName, to plumbing.Hash) error {
	obj, err := c.EncodedObject(plumbing.AnyObject, to)
	if err != nil {
		return err
	}
	if name.IsBranch() && obj.Type() != plumbing.CommitObject {
		return ErrNonCommitBranch
	}
	// A push names any old value it likes; only one the ref holds vouches for
	// the history below it.
	from := c.old[name]
	if ref, err := c.Reference(name); err != nil || ref.Hash() != from {
		from = plumbing.ZeroHash
	}
	return c.conn.check(obj, from)
}

// refUpdateFailed logs err and hides it: go-git reports the error's text to
// the pusher, and a storer error names paths on the server.
func refUpdateFailed(name plumbing.ReferenceName, err error) error {
	slog.Error("gittransport: ref update failed", "ref", name.String(), "error", err)
	return ErrRefUpdateFailed
}
