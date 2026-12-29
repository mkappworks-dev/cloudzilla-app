package service

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	SymbolNamesMax = 20

	symbolSearches      = 4
	symbolSearchTimeout = 5 * time.Second
)

var ErrSymbolSearchSlow = errors.New("the search took too long")

type SymbolSearchQuery struct {
	Text     string
	Path     string
	MayBuild bool
}

type SymbolNamePart struct {
	Text    string
	Matched bool
}

type SymbolName struct {
	symbols.Found
	Parts []SymbolNamePart
}

type SymbolNames struct {
	SymbolReach
	Names []SymbolName
	More  bool
}

// Search gives nil for a text that can't be part of a name.
func (s *SymbolService) Search(ctx context.Context, v RefView, sha string, q SymbolSearchQuery) (*SymbolNames, error) {
	repo, commit, err := s.seenCommit(ctx, v, sha)
	if err != nil {
		return nil, err
	}
	search, ok := symbols.NewSearch(q.Text, SymbolNamesMax)
	if !ok {
		return nil, nil
	}
	reach, listing, err := s.cover(ctx, v, repo, commit, q.Path, q.MayBuild)
	if err != nil {
		return nil, err
	}
	if err := s.searchNames(ctx, v.repoID(), search, listing, folderOf(q.Path)); err != nil {
		return nil, err
	}
	out := &SymbolNames{SymbolReach: reach}
	var found []symbols.Found
	found, out.More = search.Results()
	for _, f := range found {
		out.Names = append(out.Names, SymbolName{Found: f, Parts: nameParts(f.Name, search.Matched(f.Name))})
	}
	return out, nil
}

func (s *SymbolService) searchNames(ctx context.Context, repoID int64, search *symbols.Search, listing *symbolListing, folder string) error {
	limited, cancel := context.WithTimeout(ctx, symbolSearchTimeout)
	defer cancel()
	select {
	case s.searches <- struct{}{}:
		defer func() { <-s.searches }()
	case <-limited.Done():
		return cmp.Or(ctx.Err(), ErrSymbolSearchSlow)
	}
	away := func(p string) int {
		if folderOf(p) == folder {
			return 0
		}
		return 1
	}
	err := s.store.EachNames(limited, repoID, func(b store.SymbolBlob, names []byte) {
		paths := listing.paths[b]
		if len(paths) == 0 {
			return
		}
		nearest := paths[0]
		for _, p := range paths[1:] {
			if cmp.Or(cmp.Compare(away(p), away(nearest)), strings.Compare(p, nearest)) < 0 {
				nearest = p
			}
		}
		search.Add(names, nearest, away(nearest), len(paths))
	})
	if err != nil && limited.Err() != nil {
		return cmp.Or(ctx.Err(), ErrSymbolSearchSlow)
	}
	return err
}

func nameParts(name string, matched []symbols.Span) (parts []SymbolNamePart) {
	at := 0
	add := func(to int, matched bool) {
		if to > at {
			parts = append(parts, SymbolNamePart{name[at:to], matched})
		}
		at = to
	}
	for _, m := range matched {
		add(m.Start, false)
		add(m.End, true)
	}
	add(len(name), false)
	return parts
}
