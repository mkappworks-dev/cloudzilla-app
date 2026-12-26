package model

import "time"

type FormerName struct {
	Name      string
	HeldUntil time.Time
	Held      bool
	Redirects bool
	// The account that had the name was deleted.
	Orphaned bool
}
