package model

import (
	"strings"
	"time"
)

// No ref starts with it, so the caches of a Workflow of another owner are out of reach for every other Job.
const CacheNamespacePrefix = "uses:"

type CICache struct {
	ID         int64
	RepoID     int64
	Scope      string
	Key        string
	Version    string
	Size       int64
	SHA256     string
	StorageKey string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// SavedBy names the ref that saved the cache, and the source of its Workflow if that was another owner's.
func (c CICache) SavedBy() (ref, source string) {
	rest, ok := strings.CutPrefix(c.Scope, CacheNamespacePrefix)
	if !ok {
		return c.Scope, ""
	}
	i := strings.LastIndexByte(rest, ':')
	return rest[i+1:], rest[:max(i, 0)]
}

type CICacheUse struct {
	Count int
	Bytes int64
}
