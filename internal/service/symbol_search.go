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
	Person   string
}

type SymbolNames struct {
	SymbolReach
	Names []symbols.Found
	More  bool
}

func (s *SymbolService) Search(ctx context.Context, v RefView, sha string, q SymbolSearchQuery) (*SymbolNames, error) {
	repo, commit, err := s.commit(ctx, v, sha)
	if err != nil {
		return nil, err
	}
	search, ok := symbols.NewSearch(q.Text, SymbolNamesMax)
	if !ok {
		return nil, nil
	}
	reach, listing, err := s.cover(ctx, v, repo, commit, q.Path, q.MayBuild, q.Person)
	if err != nil {
		return nil, err
	}
	if err := s.searchNames(ctx, v.repoID(), search, listing, folderOf(q.Path), q.Person); err != nil {
		return nil, err
	}
	out := &SymbolNames{SymbolReach: reach}
	out.Names, out.More = search.Results()
	return out, nil
}

func (s *SymbolService) searchNames(ctx context.Context, repoID int64, search *symbols.Search, listing *symbolListing, folder, person string) error {
	limited, cancel := context.WithTimeout(ctx, symbolSearchTimeout)
	defer cancel()
	done, err := s.shares.turn(limited, symbolNameSearches, person)
	if err != nil {
		if limited.Err() != nil {
			return cmp.Or(ctx.Err(), ErrSymbolSearchSlow)
		}
		return err
	}
	defer done()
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
	err = s.store.EachNames(limited, repoID, func(b store.SymbolBlob, names []byte) {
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
