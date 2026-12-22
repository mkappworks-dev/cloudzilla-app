package model

type SortColumn struct {
	Key string
	// The direction a first click on the column picks: newest first for dates, A to Z for names.
	DescFirst bool
}

// The first column is the default order.
type SortSpec []SortColumn

// Falls back to the default column and a column's first direction when either parameter is missing or unknown.
func (s SortSpec) Resolve(key, dir string) (string, bool) {
	col := s[0]
	for _, c := range s {
		if c.Key == key {
			col = c
			break
		}
	}
	switch dir {
	case "asc":
		return col.Key, false
	case "desc":
		return col.Key, true
	}
	return col.Key, col.DescFirst
}

// The direction a header link for key sorts in: the opposite of the current one when key is already sorted, else key's
// first direction.
func (s SortSpec) Toggle(current string, currentDesc bool, key string) bool {
	if current == key {
		return !currentDesc
	}
	for _, c := range s {
		if c.Key == key {
			return c.DescFirst
		}
	}
	return false
}
