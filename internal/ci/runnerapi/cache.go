package runnerapi

const (
	MaxCacheKeyBytes    = 512
	MaxCacheRestoreKeys = 10
	CacheKeyHeader      = "X-Cache-Key"
)

type CacheRestoreRequest struct {
	Key         string   `json:"key"`
	RestoreKeys []string `json:"restore_keys"`
	Version     string   `json:"version"`
}

type CacheSaveResponse struct {
	Saved bool  `json:"saved"`
	Size  int64 `json:"size"`
}

type CacheSpec struct {
	Key         string   `json:"key"`
	Paths       []string `json:"paths"`
	RestoreKeys []string `json:"restore_keys,omitempty"`
}
