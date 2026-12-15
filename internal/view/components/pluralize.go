package components

import "strconv"

// Pluralize takes both forms because English plurals aren't regular
// (repository/repositories, reply/replies).
func Pluralize(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Count renders n with its noun: "1 entry", "12 entries".
func Count(n int, one, many string) string {
	return strconv.Itoa(n) + " " + Pluralize(n, one, many)
}

// Thousands writes n with a comma between each group of three digits.
func Thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
