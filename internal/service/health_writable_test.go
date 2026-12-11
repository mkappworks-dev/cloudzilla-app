package service

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// The container runs as an unprivileged user, so an upgraded install whose volume is still root's fails here first.
func TestCheckWritable_PermissionErrorNamesTheServerUser(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	err := checkWritable(root)
	if err == nil || !strings.Contains(err.Error(), "uid "+strconv.Itoa(os.Geteuid())) {
		t.Errorf("checkWritable = %v, want an error naming uid %d", err, os.Geteuid())
	}
}
