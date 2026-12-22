package model

type SortColumn struct {
	Key       string
	DescFirst bool
}

// The first column is the default order.
type SortSpec []SortColumn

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
