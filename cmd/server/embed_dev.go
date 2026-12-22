//go:build dev

package main

import (
	"io/fs"
	"os"
)

// router.New does fs.Sub(frontend, "frontend"), so this root must match the embed root in embed.go; the path is
// relative, so a dev build has to run from the repo root.
var frontendFS fs.FS = os.DirFS("cmd/server")
