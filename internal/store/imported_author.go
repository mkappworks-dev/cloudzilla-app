package store

func authorName(t, u string) string {
	return `CASE WHEN ` + t + `.imported_author_id IS NOT NULL AND ` + t + `.author_id = ghost_user_id() THEN ` + importedAuthor(t) +
		` ELSE COALESCE(` + u + `.username, '') END`
}

func importedAuthor(t string) string {
	return `COALESCE((SELECT ia.login || '@' || ia.host FROM imported_authors ia WHERE ia.id = ` + t + `.imported_author_id), '')`
}
