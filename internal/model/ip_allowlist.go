package model

import "time"

// IPAllowlistRule is one address range allowed to reach the Instance. With no
// enabled rule, every address may.
type IPAllowlistRule struct {
	ID        int64     `json:"id"`
	CIDR      string    `json:"cidr"`
	Label     string    `json:"label"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
}
