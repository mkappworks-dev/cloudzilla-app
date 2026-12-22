package model

import "time"

type SignupToken struct {
	ID        int64     `db:"id"         json:"id"`
	Email     string    `db:"email"      json:"email"`
	ExpiresAt time.Time `db:"expires_at" json:"expires_at"`
}
