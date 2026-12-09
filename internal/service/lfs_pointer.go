package service

import (
	"strconv"
	"strings"
)

// lfsPointerMaxBytes is the size every pointer file is under, by the LFS spec.
const lfsPointerMaxBytes = 1024

// ParseLFSPointer reads the file Git holds in a large file's place.
func ParseLFSPointer(data []byte) (LFSObject, bool) {
	if len(data) >= lfsPointerMaxBytes {
		return LFSObject{}, false
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) < 3 || lines[0] != "version https://git-lfs.github.com/spec/v1" {
		return LFSObject{}, false
	}
	obj := LFSObject{Size: -1}
	for _, line := range lines[1:] {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "oid":
			obj.OID = strings.TrimPrefix(value, "sha256:")
		case "size":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil {
				obj.Size = n
			}
		}
	}
	return obj, ValidLFSOID(obj.OID) && obj.Size >= 0
}
