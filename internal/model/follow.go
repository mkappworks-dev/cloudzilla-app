package model

import "time"

// FollowCounts is how many users follow a user and how many that user follows.
type FollowCounts struct {
	Followers int
	Following int
}

// FollowEntry is one person in a followers or following list.
type FollowEntry struct {
	UserID     int64
	Username   string
	Name       string
	Location   string
	Bio        string
	AvatarKey  string
	FollowedAt time.Time
}
