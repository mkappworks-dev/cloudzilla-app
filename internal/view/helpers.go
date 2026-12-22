package view

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
)

func EmojiChar(emoji string) string {
	m := map[string]string{
		"+1": "👍", "-1": "👎", "laugh": "😄", "hooray": "🎉",
		"confused": "😕", "heart": "❤️", "rocket": "🚀", "eyes": "👀",
	}
	if ch, ok := m[emoji]; ok {
		return ch
	}
	return emoji
}

func Percent(part, total int) int {
	if total == 0 {
		return 0
	}
	return part * 100 / total
}

// The sign-in flow returns to next once the user is authenticated.
func WithNext(path, next string) string {
	if next == "" {
		return path
	}
	return path + "?next=" + url.QueryEscape(next)
}

func PageCount(total, per int) int {
	if total <= 0 || per <= 0 {
		return 0
	}
	return (total + per - 1) / per
}

func ThreadDOMID(id int64) string {
	return "thread-" + strconv.FormatInt(id, 10)
}

// htmx targets the row with a "#id" selector, so the path is hashed: a raw '.' or '/' breaks the selector.
func LineCommentID(k LineCommentKey) string {
	return "lc-" + k.idSuffix()
}

func LineCommentFormID(k LineCommentKey) string {
	return "lc-form-" + k.idSuffix()
}

func (k LineCommentKey) idSuffix() string {
	sum := sha256.Sum256([]byte(k.Path))
	return hex.EncodeToString(sum[:8]) + "-" + k.Side + "-" + strconv.Itoa(k.Line)
}
