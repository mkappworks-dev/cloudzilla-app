package service

import (
	"context"
	"strconv"
	"strings"
)

// people offers each outside name to the account here that has verified the address on the source's profile. The address
// is compared and forgotten. The cursor is the last author's ID.
func (r *recordImporter) people(ctx context.Context) error {
	for {
		after, _ := strconv.ParseInt(r.run.job.Cursor, 10, 64)
		authors, err := r.s.authors.Unoffered(ctx, r.repo.ID, after, 100)
		if err != nil || len(authors) == 0 {
			return err
		}
		for _, a := range authors {
			account, err := r.accountOf(ctx, sourcePerson{id: a.AccountID, login: a.Login})
			if err != nil {
				return err
			}
			if account != 0 {
				if err := r.s.authors.Offer(ctx, a.ID, account); err != nil {
					return err
				}
			}
			if err := r.at(ctx, r.run.job.Stage, strconv.FormatInt(a.ID, 10)); err != nil {
				return err
			}
		}
	}
}

func (r *recordImporter) accountOf(ctx context.Context, p sourcePerson) (int64, error) {
	if p.id == r.run.job.TokenAccount {
		return r.run.job.UserID, nil
	}
	address, err := r.src.publicEmail(ctx, p)
	if address = strings.TrimSpace(address); err != nil || address == "" {
		if sourceRefused(err) {
			return 0, nil
		}
		return 0, err
	}
	owners, err := r.s.repo.users.VerifiedEmailOwners(ctx, []string{address})
	return owners[strings.ToLower(address)], err
}
