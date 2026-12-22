package model

import (
	"path"
	"time"
)

// Token names the image in URLs; who may read it follows from the repo.
type Attachment struct {
	Token       string
	RepoID      int64
	UploaderID  *int64
	StorageKey  string
	ContentType string
	Size        int64
	CreatedAt   time.Time
}

func (a Attachment) URL() string {
	return "/attachments/" + a.Token + path.Ext(a.StorageKey)
}
