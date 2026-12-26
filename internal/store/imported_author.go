package store

func authorName(t, u string) string {
	return `CASE WHEN ` + t + `.imported_author_id IS NOT NULL AND ` + t + `.author_id = ghost_user_id() THEN ` + importedAuthor(t) +
		` ELSE COALESCE(` + u + `.username, '') END`
}

func importedAuthor(t string) string {
	return `COALESCE((SELECT ia.login || '@' || ia.host FROM imported_authors ia WHERE ia.id = ` + t + `.imported_author_id), '')`
}

func importedAccount(t string) string {
	return `COALESCE((SELECT COALESCE(ia.claimed_by, ia.offered_to) FROM imported_authors ia WHERE ia.id = ` + t + `.imported_author_id), 0)`
}

func isPullAuthor(p, user string) string {
	return user + ` IN (` + p + `.author_id, ` + importedAccount(p) + `)`
}

func reviewCounts(r string) string {
	return `(` + r + `.author_id <> ghost_user_id() AND ` + r + `.imported_author_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM pull_requests own WHERE own.id = ` + r + `.pull_id AND ` + isPullAuthor("own", r+".author_id") + `))`
}
