package model

import "time"

// Holds whole lines FirstLine..FirstLine+LineCount-1, kept as one object.
type WorkflowLogChunk struct {
	ID         int64
	JobID      int64
	RepoID     int64
	Seq        int
	FirstLine  int
	LineCount  int
	SizeBytes  int
	StorageKey string
	CreatedAt  time.Time
}

// The counters outlive the chunks' expiry.
type WorkflowLogState struct {
	Bytes     int64
	Lines     int
	Truncated bool
}

// A window of a Job's log by line offset. Lines is empty and NextOffset equals Offset when the reader is caught up.
type WorkflowLogPage struct {
	Offset     int      `json:"offset"`
	NextOffset int      `json:"next_offset"`
	TotalLines int      `json:"total_lines"`
	Truncated  bool     `json:"truncated"`
	Lines      []string `json:"lines"`
	// Times[i] is when the server received the chunk that holds Lines[i], so the lines of one chunk share a time.
	Times []time.Time `json:"times,omitempty"`
}

// StorageKey never leaves the server.
type WorkflowArtifact struct {
	ID         int64     `json:"id"`
	RunID      int64     `json:"run_id"`
	JobID      int64     `json:"job_id"`
	RepoID     int64     `json:"-"`
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256"`
	StorageKey string    `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	// Filled in by the handler, which knows the owner and repo.
	DownloadURL string `json:"download_url,omitempty"`
}

// Line is 1-based, as in a `#L<n>` anchor; Snippet is the displayed text of the line, cut at 200 runes.
type WorkflowLogMatch struct {
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

// Capped means the limit stopped the scan, so more lines may match than Total says.
type WorkflowLogSearch struct {
	Matches []WorkflowLogMatch `json:"matches"`
	Total   int                `json:"total"`
	Capped  bool               `json:"capped"`
}
