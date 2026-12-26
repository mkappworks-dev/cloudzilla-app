package model

import (
	"strings"
	"time"
)

func ImportedName(login, host string) string {
	return strings.ReplaceAll(login, "@", "") + "@" + host
}

func SplitImportedName(name string) (login, host string, ok bool) {
	return strings.Cut(name, "@")
}

func IsImportedName(name string) bool { return strings.Contains(name, "@") }

func PersonName(name string) string {
	if login, host, ok := SplitImportedName(name); ok {
		return login + " (" + host + ")"
	}
	return name
}

func SamePerson(aID int64, aName string, bID int64, bName string) bool {
	if aID != bID {
		return false
	}
	return aName == bName || (!IsImportedName(aName) && !IsImportedName(bName))
}

type ImportedAuthor struct {
	ID, RepoID             int64
	Host, AccountID, Login string
	Repository             string
}

func (a ImportedAuthor) Name() string { return ImportedName(a.Login, a.Host) }

type ImportedContribution struct {
	ImportedAuthor
	Claimed                                                 bool
	ClaimedAt                                               *time.Time
	Issues, Pulls, Discussions, Comments, Reviews, Releases int
	Threads                                                 []ImportedThread
}

type ImportedThread struct {
	Kind      string
	Number    int
	Title     string
	CreatedAt time.Time
}
