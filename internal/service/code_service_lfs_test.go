package service_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestParseLFSPointer(t *testing.T) {
	oid := "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	got, ok := service.ParseLFSPointer([]byte("version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nsize 12345\n"))
	if !ok || got != (service.LFSObject{OID: oid, Size: 12345}) {
		t.Errorf("got %+v %v", got, ok)
	}
	for name, data := range map[string]string{
		"text":    "hello\n",
		"no size": "version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nx y\n",
		"bad oid": "version https://git-lfs.github.com/spec/v1\noid sha256:zz\nsize 1\n",
	} {
		if _, ok := service.ParseLFSPointer([]byte(data)); ok {
			t.Errorf("%s parsed as a pointer", name)
		}
	}
}
