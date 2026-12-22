//go:build !dev

package layout

import "github.com/a-h/templ"

func devReload() templ.Component { return templ.NopComponent }
