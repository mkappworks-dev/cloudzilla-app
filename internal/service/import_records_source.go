package service

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// importSource reads one repository from a provider. A cursor is "" for the first page and otherwise what the page
// before returned, so a job can go on where it stopped.
type importSource interface {
	api() *sourceClient
	check(ctx context.Context, job model.Import) (sourceInfo, error)
	labels(ctx context.Context, cursor string) ([]importLabel, string, error)
	milestones(ctx context.Context) ([]sourceMilestone, error)
	issues(ctx context.Context, cursor string) ([]sourceIssue, string, error)
	pinned(ctx context.Context) ([]int, error)
	pulls(ctx context.Context, cursor string) ([]sourcePull, string, error)
	// pullDetails fills in what the listing leaves out.
	pullDetails(ctx context.Context, p *sourcePull) error
	pullTalk(ctx context.Context, number int) (sourceTalk, error)
	releases(ctx context.Context, cursor string) ([]sourceRelease, string, error)
	publicEmail(ctx context.Context, p sourcePerson) (string, error)
}

// Only one of these is implemented: GitHub lists the comments of a whole repository at once, GitLab those of one issue.
type (
	repoCommentLister interface {
		comments(ctx context.Context, cursor string) ([]sourceComment, string, error)
	}
	issueCommentLister interface {
		issueComments(ctx context.Context, number int) ([]sourceComment, error)
	}
)

type sourceInfo struct {
	// Whether anything the job asks for is closed to the public.
	private bool
	// The highest issue or pull request number.
	floor   int
	account string
}

type sourcePerson struct{ id, login string }

// Shown for someone the source itself no longer names. Nobody is ever offered it.
var sourceNobody = sourcePerson{id: "0", login: "ghost"}

type importLabel struct{ name, color, description string }

type sourceMilestone struct {
	key string
	// 0 for a milestone of a group, which takes the next free number.
	number             int
	title, description string
	closed             bool
	due                *time.Time
	created, updated   time.Time
	closedAt           *time.Time
	url                string
}

type sourceIssue struct {
	number           int
	title, body      string
	author           sourcePerson
	closed           bool
	notPlanned       bool
	created, updated time.Time
	closedAt         *time.Time
	closedBy         sourcePerson
	labels           []string
	milestone        string
	locked, private  bool
	url, apiURL      string
}

type sourcePull struct {
	sourceIssue
	draft            bool
	merged           bool
	mergedAt         *time.Time
	mergedBy         sourcePerson
	mergeCommit      string
	head, base       string
	headSHA, baseSHA string
	fromFork         bool
	headRepo         string
}

type sourceComment struct {
	key              string
	number           int
	onPull           bool
	internal         bool
	author           sourcePerson
	body             string
	created, updated time.Time
	url, apiURL      string
}

type sourceReview struct {
	key       string
	author    sourcePerson
	state     model.PRReviewState
	body      string
	submitted time.Time
	commit    string
	url       string
	apiURL    string
}

type sourceThread struct {
	key             string
	path, side      string
	startLine, line int
	// The line is in this commit's file or, with beforeCommit, in the file as the pull request found it.
	commit       string
	beforeCommit bool
	// Empty unless the file was renamed.
	oldPath    string
	outdated   bool
	resolved   bool
	resolvedBy sourcePerson
	resolvedAt time.Time
	comments   []sourceLineComment
}

// Here every thread is on a line, so one about a whole file goes to its first.
const importFileLine = 1

type sourceLineComment struct {
	sourceComment
	review string
}

type sourceTalk struct {
	reviews  []sourceReview
	threads  []sourceThread
	comments []sourceComment
}

type sourceRelease struct {
	key               string
	tag, name, body   string
	draft, prerelease bool
	created           time.Time
	published         *time.Time
	author            sourcePerson
	files             []importFile
	externalLinks     []importFile
	url, apiURL       string
}

type importFile struct {
	key, name, address string
	// 0 when the source doesn't say.
	size int64
	// Whether the token may go along: the address is not merely what somebody at the source typed.
	trusted bool
}

func (c *sourceClient) api() *sourceClient { return c }

// openFile answers with the file's bytes. The token goes along only while the address is the API's own origin.
func (c *sourceClient) openFile(ctx context.Context, address string, tries int) (*http.Response, error) {
	hasty := *c
	hasty.tries = tries
	return hasty.open(ctx, http.MethodGet, address, "application/octet-stream", nil)
}

// openAsAnyone is for an address that somebody at the source wrote. With the token it could fetch what the importer may
// read and the writer may not, and the import would publish it.
func (c *sourceClient) openAsAnyone(ctx context.Context, address string, tries int) (*http.Response, error) {
	anyone := *c
	anyone.token = importToken{}
	guard := &importGuard{tokenOrigins: []*url.URL{}}
	if outer := importGuardFrom(ctx); outer != nil {
		guard.allowLocal, guard.maxErrorBytes = outer.allowLocal, outer.maxErrorBytes
	}
	return anyone.openFile(withImportGuard(ctx, guard), address, tries)
}

// One issue's comments or reviews are held in memory together, so an endless listing has to end.
const (
	sourceMaxPages     = 1000
	sourceMaxPerThing  = 20000
	sourceMaxListBytes = 4 * importMaxJSONBytes
)

func allPages[T any](c *sourceClient, fetch func(cursor string) ([]T, string, error)) ([]T, error) {
	var out []T
	cursor, start := "", c.received
	for range sourceMaxPages {
		items, next, err := fetch(cursor)
		if err != nil {
			return nil, err
		}
		if out = append(out, items...); len(out) > sourceMaxPerThing || c.received-start > sourceMaxListBytes {
			break
		}
		if next == "" {
			return out, nil
		}
		cursor = next
	}
	return nil, errSourceTooLarge
}
