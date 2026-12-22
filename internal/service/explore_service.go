package service

import (
	"context"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const exploreLimit = 25

func periodToDuration(period string) time.Duration {
	switch period {
	case "daily":
		return 24 * time.Hour
	case "monthly":
		return 30 * 24 * time.Hour
	default:
		return 7 * 24 * time.Hour
	}
}

type ExploreService struct {
	explore *store.ExploreStore
}

func NewExploreService(explore *store.ExploreStore) *ExploreService {
	return &ExploreService{explore: explore}
}

const ExplorePageSize = exploreLimit

// Tab is "trending", "newest" or "forked"; Page counts from 1.
type ExploreQuery struct {
	Tab      string
	Period   string
	Text     string
	Language string
	Page     int
}

func (s *ExploreService) Repos(ctx context.Context, q ExploreQuery) ([]model.RepositoryWithStats, int, error) {
	order := store.ExploreByTrending
	switch q.Tab {
	case "newest":
		order = store.ExploreByNewest
	case "forked":
		order = store.ExploreByForks
	}
	page := max(q.Page, 1)
	return s.explore.ListPublicRepos(ctx, order, time.Now().Add(-periodToDuration(q.Period)), store.ExploreFilter{
		Text:     strings.TrimSpace(q.Text),
		Language: q.Language,
		Limit:    ExplorePageSize,
		Offset:   (page - 1) * ExplorePageSize,
	})
}

func (s *ExploreService) Languages(ctx context.Context) ([]string, error) {
	return s.explore.PublicLanguages(ctx)
}
