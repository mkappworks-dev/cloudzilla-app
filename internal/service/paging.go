package service

func clampPage(page, perPage, total int) (clamped, totalPages, offset int) {
	totalPages = max(1, (total+perPage-1)/perPage)
	clamped = min(max(page, 1), totalPages)
	return clamped, totalPages, (clamped - 1) * perPage
}
