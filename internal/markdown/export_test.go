package markdown

// SetHighlightCap shrinks the per-document highlight byte cap, so a test needn't lex 256 KiB under a wall-clock budget.
func SetHighlightCap(t interface {
	Cleanup(func())
}, bytes int) {
	old := highlightBytes
	highlightBytes = bytes
	t.Cleanup(func() { highlightBytes = old })
}
