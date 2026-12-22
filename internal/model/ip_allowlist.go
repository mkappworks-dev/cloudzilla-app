package model

import "time"

// With no enabled rule, every address may reach the Instance.
type IPAllowlistRule struct {
	ID        int64     `json:"id"`
	CIDR      string    `json:"cidr"`
	Label     string    `json:"label"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
}
