package service

import (
	"errors"
	"testing"
)

func TestAPIContents_RefusesAFileOverTheCapAndAnUnknownPath(t *testing.T) {
	r := newTipTestRepo(t)
	r.commit(t, "main", "big.txt", "0123456789")

	file, _, err := r.svc.APIContents(r.owner, r.name, "main", "big.txt", 10)
	if err != nil || file.Size != 10 {
		t.Fatalf("at the cap: %+v, %v", file, err)
	}
	if _, _, err := r.svc.APIContents(r.owner, r.name, "main", "big.txt", 9); !errors.Is(err, ErrBlobTooLarge) {
		t.Errorf("over the cap: err = %v, want ErrBlobTooLarge", err)
	}
	for _, path := range []string{"nope.txt", "big.txt/inside", "../big.txt", "a//b"} {
		if _, _, err := r.svc.APIContents(r.owner, r.name, "main", path, 10); !errors.Is(err, ErrPathNotFound) {
			t.Errorf("%q: err = %v, want ErrPathNotFound", path, err)
		}
	}
}
