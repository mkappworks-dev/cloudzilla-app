package service

import (
	"context"
	"errors"
	"testing"
)

func TestAPIContents_OmitsAFileOverTheCapAndRefusesAnUnknownPath(t *testing.T) {
	r := newTipTestRepo(t)
	r.commit(t, "main", "big.txt", "0123456789")

	file, _, err := r.svc.APIContents(context.Background(), FullViewOf(r.owner, r.name), "main", "big.txt", 10)
	if err != nil || file.Size != 10 {
		t.Fatalf("at the cap: %+v, %v", file, err)
	}
	file, _, err = r.svc.APIContents(context.Background(), FullViewOf(r.owner, r.name), "main", "big.txt", 9)
	if err != nil || file.Encoding != "none" || file.Content != "" || file.Size != 10 {
		t.Errorf("over the cap: %+v, %v; want metadata only", file, err)
	}
	for _, path := range []string{"nope.txt", "big.txt/inside", "../big.txt", "a//b"} {
		if _, _, err := r.svc.APIContents(context.Background(), FullViewOf(r.owner, r.name), "main", path, 10); !errors.Is(err, ErrPathNotFound) {
			t.Errorf("%q: err = %v, want ErrPathNotFound", path, err)
		}
	}
}
