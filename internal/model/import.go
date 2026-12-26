package model

import "time"

type ImportStatus string

const (
	ImportQueued    ImportStatus = "queued"
	ImportRunning   ImportStatus = "running"
	ImportWaiting   ImportStatus = "waiting"
	ImportPaused    ImportStatus = "paused"
	ImportDone      ImportStatus = "done"
	ImportFailed    ImportStatus = "failed"
	ImportCancelled ImportStatus = "cancelled"
)

type ImportStage string

const (
	ImportStageClone       ImportStage = "clone"
	ImportStageRetry       ImportStage = "retry"
	ImportStagePublish     ImportStage = "publish"
	ImportStagePublished   ImportStage = "published"
	ImportStageLabels      ImportStage = "labels"
	ImportStageMilestones  ImportStage = "milestones"
	ImportStageIssues      ImportStage = "issues"
	ImportStagePulls       ImportStage = "pulls"
	ImportStageComments    ImportStage = "comments"
	ImportStageReviews     ImportStage = "reviews"
	ImportStageDiscussions ImportStage = "discussions"
	ImportStageReplies     ImportStage = "replies"
	ImportStageReleases    ImportStage = "releases"
	ImportStageWiki        ImportStage = "wiki"
	ImportStagePeople      ImportStage = "people"
	ImportStageImages      ImportStage = "images"
	ImportStageFiles       ImportStage = "package_files"
)

const (
	ImportProviderGitHub = "github"
	ImportProviderGitLab = "gitlab"
)

type Import struct {
	ID              string
	UserID          int64
	RepoID          *int64
	SourceURL       string
	AuthUsername    string
	HasToken        bool
	TokenEnc        []byte
	TargetOwnerID   int64
	TargetOrgID     int64
	Owner           string
	Name            string
	Description     string
	Private         bool
	Mirror          bool
	MirrorInterval  time.Duration
	Provider        string
	Issues          bool
	Pulls           bool
	Wiki            bool
	Releases        bool
	Discussions     bool
	Packages        bool
	SourcePrivate   bool
	PublicConfirmed bool
	NumberFloor     int
	TokenAccount    string
	Totals          map[ImportKind]int
	Status          ImportStatus
	Stage           ImportStage
	Cursor          string
	Records         int
	Progress        string
	Error           string
	Warning         string
	ResumeAt        *time.Time
	Deadline        *time.Time
	CreatedAt       time.Time
	StartedAt       time.Time
	FinishedAt      *time.Time
	Problems        int
}

func (j Import) Finished() bool {
	return j.Status == ImportDone || j.Status == ImportFailed || j.Status == ImportCancelled
}

func (j Import) Took() time.Duration {
	if j.Stopped() && j.FinishedAt != nil {
		return j.FinishedAt.Sub(j.StartedAt)
	}
	return time.Since(j.StartedAt)
}

func (j Import) NeedsToken() bool { return j.HasMetadata() || j.AuthUsername != "" }

func (j Import) AsksPublic() bool { return j.SourcePrivate && !j.Private && !j.PublicConfirmed }

func (j Import) Stopped() bool { return j.Finished() || j.Status == ImportPaused }

func (j Import) HasMetadata() bool {
	return j.Issues || j.Pulls || j.Wiki || j.Releases || j.Discussions || j.Packages
}
