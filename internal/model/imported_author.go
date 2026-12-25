package model

import (
	"strings"
	"time"
)

// ImportedName is how a person from an import's source is written: login@host. A username can't hold an "@", so it
// never equals a local account's, and code that compares, links or looks up names treats the two as different people.
func ImportedName(login, host string) string {
	return strings.ReplaceAll(login, "@", "") + "@" + host
}

func SplitImportedName(name string) (login, host string, ok bool) {
	return strings.Cut(name, "@")
}

func IsImportedName(name string) bool { return strings.Contains(name, "@") }

// PersonName is name as people read it, with the host spelled out for someone from another server.
func PersonName(name string) string {
	if login, host, ok := SplitImportedName(name); ok {
		return login + " (" + host + ")"
	}
	return name
}

// SamePerson tells apart the outside people who share the ghost's ID until they claim their name.
func SamePerson(aID int64, aName string, bID int64, bName string) bool {
	if aID != bID {
		return false
	}
	return aName == bName || (!IsImportedName(aName) && !IsImportedName(bName))
}

// ImportedAuthor is someone who wrote in a repository before it was imported.
type ImportedAuthor struct {
	ID, RepoID             int64
	Host, AccountID, Login string
	// owner/name, where the query reads it.
	Repository string
}

func (a ImportedAuthor) Name() string { return ImportedName(a.Login, a.Host) }

// ImportedContribution is an outside name offered to an account, or claimed by it, with what stands under it.
type ImportedContribution struct {
	ImportedAuthor
	Claimed                                    bool
	ClaimedAt                                  *time.Time
	Issues, Pulls, Comments, Reviews, Releases int
	Threads                                    []ImportedThread
}

type ImportedThread struct {
	Pull      bool
	Number    int
	Title     string
	CreatedAt time.Time
}
