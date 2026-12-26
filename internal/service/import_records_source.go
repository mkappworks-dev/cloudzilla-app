package service

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type importSource interface {
	api() *sourceClient
	check(ctx context.Context, job model.Import) (sourceInfo, error)
	totals(ctx context.Context, job model.Import, out importTotals) error
	labels(ctx context.Context, cursor string) ([]importLabel, string, error)
	milestones(ctx context.Context) ([]sourceMilestone, error)
	issues(ctx context.Context, cursor string) ([]sourceIssue, string, error)
	pinned(ctx context.Context) ([]int, error)
	pulls(ctx context.Context, cursor string) ([]sourcePull, string, error)
	pullDetails(ctx context.Context, p *sourcePull) error
	pullTalk(ctx context.Context, number int) (sourceTalk, error)
	releases(ctx context.Context, cursor string) ([]sourceRelease, string, error)
	publicEmail(ctx context.Context, p sourcePerson) (string, error)
}

type (
	repoCommentLister interface {
		comments(ctx context.Context, cursor string) ([]sourceComment, string, error)
	}
	issueCommentLister interface {
		issueComments(ctx context.Context, number int) ([]sourceComment, error)
	}
)

type sourceInfo struct {
	private bool
	floor   int
	account string
	about   model.SourceAbout
}

func sourceAbout(description, website, license string, topics []string) model.SourceAbout {
	about := model.SourceAbout{Description: clip(oneLine(description), importMaxAboutLen), Topics: []string{}}
	if site, err := normalizeWebsite(website); err == nil {
		about.Website = site
	}
	if license != "NOASSERTION" {
		about.License = license
	}
	for _, t := range topics {
		t = strings.Join(strings.Fields(strings.ToLower(t)), "-")
		if len(about.Topics) < maxTopics && validateTopicName(t) == nil && !slices.Contains(about.Topics, t) {
			about.Topics = append(about.Topics, t)
		}
	}
	return about
}

type sourcePerson struct{ id, login string }

var sourceNobody = sourcePerson{id: "0", login: "ghost"}

type importLabel struct{ name, color, description string }

type sourceMilestone struct {
	key                string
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
	commit          string
	beforeCommit    bool
	oldPath         string
	outdated        bool
	resolved        bool
	resolvedBy      sourcePerson
	resolvedAt      time.Time
	comments        []sourceLineComment
}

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
	size               int64
	trusted            bool
}

func (c *sourceClient) api() *sourceClient { return c }

func (c *sourceClient) openFile(ctx context.Context, address string, tries int) (*http.Response, error) {
	hasty := *c
	hasty.tries = tries
	return hasty.open(ctx, http.MethodGet, address, "application/octet-stream", nil)
}

func (c *sourceClient) openAsAnyone(ctx context.Context, address string, tries int) (*http.Response, error) {
	anyone := *c
	anyone.token = importToken{}
	guard := &importGuard{tokenOrigins: []*url.URL{}}
	if outer := importGuardFrom(ctx); outer != nil {
		guard.allowLocal, guard.maxErrorBytes = outer.allowLocal, outer.maxErrorBytes
	}
	return anyone.openFile(withImportGuard(ctx, guard), address, tries)
}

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
