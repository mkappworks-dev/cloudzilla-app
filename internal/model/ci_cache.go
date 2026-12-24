package model

import "time"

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

type CICacheUse struct {
	Count int
	Bytes int64
}
