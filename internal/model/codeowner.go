package model

type CodeOwnerRule struct {
	Pattern string
	Owners  []string // usernames without the leading "@"
}
