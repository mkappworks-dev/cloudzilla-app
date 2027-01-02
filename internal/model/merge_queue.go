package model

import "time"

type MergeQueue struct {
	ID     int64
	RepoID int64
	Branch string
}

type MergeQueueState string

const (
	MergeQueueWaiting MergeQueueState = "waiting"
	MergeQueueTesting MergeQueueState = "testing"
	// MergeQueueLanding is set just before the branch moves, so that a stop in between can be told from one before.
	MergeQueueLanding MergeQueueState = "landing"
)

// The note of a waiting entry says why it isn't built yet: a kind, and for some the number of a pull request ahead.
const (
	MergeQueueNotePrivate  = "private"
	MergeQueueNoteFork     = "fork"
	MergeQueueNoteConflict = "conflict"
)

// MergeQueueEntry is a pull request in a queue, or a Stack member with those below it.
type MergeQueueEntry struct {
	ID      int64
	QueueID int64
	// AddedBy is nil once the account is gone.
	AddedBy     *int64
	AddedByName string
	CreatedAt   time.Time
	Strategy    string
	Message     string
	// Auto is set when auto-merge added it, so that its content is judged as nobody's.
	Auto bool
	// Targets limits what a token may write to, as in Claims.
	Targets []string
	// PublishTo is the invite list that the person agreed to show private commits to, 0 for everybody, nil for nobody.
	PublishTo *int64
	// RunsApproved says that somebody who can write read the commits of a fork in it, so that their Workflows may run.
	RunsApproved bool
	State        MergeQueueState
	Note         string
	// BaseSHA is the commit that the queue commit CommitSHA was built on.
	BaseSHA   string
	CommitSHA string
	// TestedSHA is the commit whose checks count: CommitSHA, or a head with the same files whose checks have passed.
	TestedSHA string
	BuiltAt   *time.Time
	// Pulls are its pull requests, the Bottom of the stack first.
	Pulls []MergeQueuePull
}

// MergeQueuePull holds what one pull request had when its entry was made, and where it is in the queue commit.
type MergeQueuePull struct {
	PullID    int64
	Number    int
	HeadSHA   string
	BaseSHA   string
	ResultSHA string
	Message   string
}

// Top is the pull request that was added, whose number names the entry's ref.
func (e *MergeQueueEntry) Top() MergeQueuePull { return e.Pulls[len(e.Pulls)-1] }

// MergeQueuePlace is where a pull request is queued. Place counts from 1, and is 0 when the viewer may not know it.
type MergeQueuePlace struct {
	Branch string
	Place  int
}
