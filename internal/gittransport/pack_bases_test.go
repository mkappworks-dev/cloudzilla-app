package gittransport

import (
	"context"
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/memory"
)

func TestExternalBase_AnswersTheSameForEverySize(t *testing.T) {
	absent := plumbing.NewHash("1234567890abcdef1234567890abcdef12345678")
	for _, size := range []int{10, 1000, largeObject + 1} {
		st := memory.NewStorage()
		obj := st.NewEncodedObject()
		obj.SetType(plumbing.BlobObject)
		w, err := obj.Writer()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		stored, err := st.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		external := func(h plumbing.Hash, limit *visibility) error {
			conn := newConnectivity(st)
			conn.limit = limit
			r := &packResolver{ctx: context.Background(), max: 1, maxRebuilt: 100, bases: pushBases{s: &casStorer{Storer: st, conn: conn}}}
			defer r.release()
			_, err := r.external(h)
			return err
		}
		none := func() *visibility {
			return newVisibility(st, func(plumbing.Hash) (bool, error) { return false, nil })
		}
		for _, h := range []plumbing.Hash{stored, absent} {
			if err := external(h, none()); !errors.Is(err, plumbing.ErrObjectNotFound) {
				t.Errorf("%d bytes, stored %v: %v", size, h == stored, err)
			}
		}
		var over *PackLimitError
		if err := external(stored, nil); errors.As(err, &over) != (size > 100) {
			t.Errorf("%d bytes without a limited view: %v", size, err)
		}
	}
}
