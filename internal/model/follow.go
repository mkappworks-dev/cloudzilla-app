package model

import "time"

type FollowCounts struct {
	Followers int
	Following int
}

type FollowEntry struct {
	UserID     int64
	Username   string
	Name       string
	Location   string
	Bio        string
	AvatarKey  string
	FollowedAt time.Time
}

// Page is clamped to [1, TotalPages].
type FollowPage struct {
	Entries    []FollowEntry
	Page       int
	TotalPages int
}

type FollowResult struct {
	Followee          string
	Following         bool
	FolloweeFollowers int
	FollowerFollowing int
}
