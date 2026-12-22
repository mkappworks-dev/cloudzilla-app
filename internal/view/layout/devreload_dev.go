//go:build dev

package layout

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// probeMux serves /_dev/reload.js. Only the layout loads it: HTMX fragments render without it, so the page never ends up
// with two streams.
//
// A literal path rather than assets.URL: the file is not in the asset tree, so there is no hash to resolve, and it is
// deliberately served uncached.
func devReload() templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `<script src="/_dev/reload.js" defer></script>`)
		return err
	})
}
