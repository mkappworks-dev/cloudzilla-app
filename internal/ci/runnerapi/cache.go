package runnerapi

const (
	MaxCacheKeyBytes    = 512
	MaxCacheRestoreKeys = 10
	// CacheKeyHeader names the restored cache, query-escaped because a key may hold any printable text.
	CacheKeyHeader = "X-Cache-Key"
)

// Version is a SHA-256 in hex of what must match besides the key: the architecture and the path list. A miss answers
// 204, a hit the archive.
type CacheRestoreRequest struct {
	Key         string   `json:"key"`
	RestoreKeys []string `json:"restore_keys"`
	Version     string   `json:"version"`
}

// Saved is false when the key already had a cache, which is kept.
type CacheSaveResponse struct {
	Saved bool  `json:"saved"`
	Size  int64 `json:"size"`
}

// CacheSpec is an entry of a Job's cache list with its expressions unresolved. A path is relative to the checkout or
// starts with ~/.
type CacheSpec struct {
	Key         string   `json:"key"`
	Paths       []string `json:"paths"`
	RestoreKeys []string `json:"restore_keys,omitempty"`
}
