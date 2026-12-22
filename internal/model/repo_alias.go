package model

import "time"

type RepoAlias struct {
	ID        int64     `db:"id"         json:"id"`
	RepoID    int64     `db:"repo_id"    json:"repo_id"`
	OwnerName string    `db:"owner_name" json:"owner"`
	Name      string    `db:"name"       json:"name"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}
