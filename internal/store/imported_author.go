package store

// authorName is the name of the person who wrote row t, whose account is the users row u.
func authorName(t, u string) string {
	return `CASE WHEN ` + t + `.imported_author_id IS NOT NULL AND ` + t + `.author_id = ghost_user_id() THEN ` + importedAuthor(t) +
		` ELSE COALESCE(` + u + `.username, '') END`
}

// importedAuthor is where row t was written, also once a local account has claimed it; ” for one written here.
func importedAuthor(t string) string {
	return `COALESCE((SELECT ia.login || '@' || ia.host FROM imported_authors ia WHERE ia.id = ` + t + `.imported_author_id), '')`
}
