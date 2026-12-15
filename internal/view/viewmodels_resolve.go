package view

// PullResolveData is the resolve-conflicts page. Payload is what the page's Alpine component reads.
type PullResolveData struct {
	BasePage
	Owner, RepoName string
	Number          int
	Base, Head      string
	PullURL         string
	Payload         ResolvePayload
}

// ResolvePayload is embedded as JSON; the tips are the ones the conflicts were read at, sent back with the resolution.
type ResolvePayload struct {
	BaseTip        string        `json:"baseTip"`
	HeadTip        string        `json:"headTip"`
	SubmitURL      string        `json:"submitUrl"`
	PullURL        string        `json:"pullUrl"`
	BaseBranch     string        `json:"baseBranch"`
	HeadBranch     string        `json:"headBranch"`
	DefaultMessage string        `json:"defaultMessage"`
	Files          []ResolveFile `json:"files"`
}

// ResolveFile is one conflicting path. For a text file Chunks hold the whole merged file, stable lines and the hunks
// both branches changed; AutoChoice is set when no hunk is left to choose (both sides made the same change).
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

// ResolveChunk is a run of stable Lines, or a hunk with the head branch's and the base branch's lines.
type ResolveChunk struct {
	Conflict bool     `json:"conflict,omitempty"`
	Lines    []string `json:"lines,omitempty"`
	Head     []string `json:"head,omitempty"`
	Base     []string `json:"base,omitempty"`
}
