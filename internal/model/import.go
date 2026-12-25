package model

import "time"

type ImportStatus string

const (
	ImportQueued  ImportStatus = "queued"
	ImportRunning ImportStatus = "running"
	// Waits for the source's rate limit until ResumeAt.
	ImportWaiting ImportStatus = "waiting"
	// Waits for a person: the token was dropped, or the source asks for a decision. Error says why.
	ImportPaused    ImportStatus = "paused"
	ImportDone      ImportStatus = "done"
	ImportFailed    ImportStatus = "failed"
	ImportCancelled ImportStatus = "cancelled"
)

type ImportStage string

const (
	ImportStageClone ImportStage = "clone"
	// A retry of a job whose repository exists: the source and its new token are checked before anything is read.
	ImportStageRetry ImportStage = "retry"
	// The repository row exists, but its content may not be in place yet.
	ImportStagePublish    ImportStage = "publish"
	ImportStagePublished  ImportStage = "published"
	ImportStageLabels     ImportStage = "labels"
	ImportStageMilestones ImportStage = "milestones"
	ImportStageIssues     ImportStage = "issues"
	ImportStagePulls      ImportStage = "pulls"
	ImportStageComments   ImportStage = "comments"
	ImportStageReviews    ImportStage = "reviews"
	ImportStageReleases   ImportStage = "releases"
	ImportStageWiki       ImportStage = "wiki"
	// Offers outside names to accounts here.
	ImportStagePeople ImportStage = "people"
)

const (
	ImportProviderGitHub = "github"
	ImportProviderGitLab = "gitlab"
)

type Import struct {
	ID            string
	UserID        int64
	RepoID        *int64
	SourceURL     string
	AuthUsername  string
	HasToken      bool
	TokenEnc      []byte
	TargetOwnerID int64
	TargetOrgID   int64
	// Owner and Name follow the repository's renames once it exists.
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
	SourcePrivate   bool
	PublicConfirmed bool
	NumberFloor     int
	// The source's account ID of the token's owner.
	TokenAccount string
	Status       ImportStatus
	Stage        ImportStage
	Cursor       string
	// How many records have been read since the first stage began, for import.max_records.
	Records    int
	Progress   string
	Error      string
	Warning    string
	ResumeAt   *time.Time
	Deadline   *time.Time
	CreatedAt  time.Time
	FinishedAt *time.Time
}

// Finished is false for a paused job: a retry continues it.
func (j Import) Finished() bool {
	return j.Status == ImportDone || j.Status == ImportFailed || j.Status == ImportCancelled
}

// NeedsToken says whether a retry has to bring one: the job's own was dropped when it stopped.
func (j Import) NeedsToken() bool { return j.HasMetadata() || j.AuthUsername != "" }

// AsksPublic says whether a retry has to confirm that a private source is copied into a public repository.
func (j Import) AsksPublic() bool { return j.SourcePrivate && !j.Private && !j.PublicConfirmed }

// Stopped is true for a paused job too.
func (j Import) Stopped() bool { return j.Finished() || j.Status == ImportPaused }

func (j Import) HasMetadata() bool { return j.Issues || j.Pulls || j.Wiki || j.Releases }
