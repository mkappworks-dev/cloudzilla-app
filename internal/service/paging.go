package service

// clampPage pins page to [1, totalPages] for total rows shown perPage at a time, so a page past the end shows the
// last one, and returns the row offset it starts at.
func clampPage(page, perPage, total int) (clamped, totalPages, offset int) {
	totalPages = max(1, (total+perPage-1)/perPage)
	clamped = min(max(page, 1), totalPages)
	return clamped, totalPages, (clamped - 1) * perPage
}
