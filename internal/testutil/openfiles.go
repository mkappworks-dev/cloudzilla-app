package testutil

import (
	"os"
	"testing"
)

func OpenFiles(t *testing.T) int {
	t.Helper()
	files, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skip("no list of open files here")
	}
	return len(files)
}
