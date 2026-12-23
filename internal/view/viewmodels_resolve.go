package view

type PullResolveData struct {
	BasePage
	Owner, RepoName string
	Number          int
	Base, Head      string
	PullURL         string
	Payload         ResolvePayload
}

// The tips are the ones the conflicts were read at, sent back with the resolution.
type ResolvePayload struct {
	BaseTip        string        `json:"baseTip"`
	HeadTip        string        `json:"headTip"`
	SubmitURL      string        `json:"submitUrl"`
	PullURL        string        `json:"pullUrl"`
	BaseBranch     string        `json:"baseBranch"`
	HeadBranch     string        `json:"headBranch"`
	DefaultMessage string        `json:"defaultMessage"`
	Files          []ResolveFile `json:"files"`
	// Restack is set when the page replays commits instead of merging the base branch.
	Restack *ResolveRestack `json:"restack,omitempty"`
}

type ResolveRestack struct {
	FromTip string      `json:"fromTip"`
	Step    ResolveStep `json:"step"`
	// Parent is the pull request the base branch belongs to, or zero.
	Parent int `json:"-"`
	// Approvers approved the head that the restack replaces.
	Approvers []string `json:"approvers"`
	// Above is the next pull request up the Stack, or zero.
	Above int `json:"above"`
}

// ResolveStep is how far a restack gets with the answers so far.
type ResolveStep struct {
	Commits []ResolveCommit `json:"commits"`
	// Current is the index of the commit Files are for, or -1 when no conflict is left.
	Current int           `json:"current"`
	Files   []ResolveFile `json:"files,omitempty"`
	// Blocked says why commit Current can't be resolved in the browser.
	Blocked string `json:"blocked,omitempty"`
}

// ResolveCommit's State is a service.RestackCommitState.
type ResolveCommit struct {
	SHA   string   `json:"sha"`
	Title string   `json:"title"`
	State string   `json:"state"`
	Files []string `json:"files,omitempty"`
}

// AutoChoice is set when no hunk is left to choose: both sides made the same change.
type ResolveFile struct {
	Path       string         `json:"path"`
	Kind       string         `json:"kind"`
	Label      string         `json:"label"`
	Auto       bool           `json:"auto"`
	AutoChoice string         `json:"autoChoice,omitempty"`
	KeepSide   string         `json:"keepSide,omitempty"`
	HeadInfo   string         `json:"headInfo,omitempty"`
	BaseInfo   string         `json:"baseInfo,omitempty"`
	Chunks     []ResolveChunk `json:"chunks,omitempty"`
}

type ResolveChunk struct {
	Conflict bool     `json:"conflict,omitempty"`
	Lines    []string `json:"lines,omitempty"`
	Head     []string `json:"head,omitempty"`
	Base     []string `json:"base,omitempty"`
}
