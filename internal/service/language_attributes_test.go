package service

import (
	"maps"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestComposition_FollowsGitattributes(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		attributes map[string]string
		want       map[string]int64
	}{
		"none":               {nil, map[string]int64{"Go": 4, "C": 1}},
		"generated":          {map[string]string{".gitattributes": "*.pb.go linguist-generated"}, map[string]int64{"Go": 1, "C": 1}},
		"vendored":           {map[string]string{".gitattributes": "lib/** linguist-vendored"}, map[string]int64{"Go": 4}},
		"vendor counts":      {map[string]string{".gitattributes": "vendor/** -linguist-vendored"}, map[string]int64{"Go": 20, "C": 1}},
		"language":           {map[string]string{".gitattributes": "*.h linguist-language=c++\n*.tpl linguist-language=Vue"}, map[string]int64{"Go": 4, "C++": 1, "Vue": 64}},
		"scss":               {map[string]string{".gitattributes": "*.tpl linguist-language=SCSS"}, map[string]int64{"Go": 4, "C": 1, "Sass": 64}},
		"nested":             {map[string]string{"lib/.gitattributes": "*.h linguist-language=C++"}, map[string]int64{"Go": 4, "C++": 1}},
		"an unknown one":     {map[string]string{".gitattributes": "*.h linguist-language=<b>x</b>"}, map[string]int64{"Go": 4, "C": 1}},
		"more than is taken": {map[string]string{".gitattributes": "*.go linguist-generated\n" + strings.Repeat("*a*a*a*b -diff\n", 9_999)}, map[string]int64{"Go": 4, "C": 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"main.go": "1", "api/a.pb.go": "123", "lib/a.h": "1", "vendor/x/a.go": strings.Repeat("x", 16), "page.tpl": strings.Repeat("x", 64)}
			if name == "more than is taken" {
				for i := range 400 {
					files[strings.Repeat("a", 200)+string(rune('a'+i%26))+strings.Repeat("a", i/26)] = ""
				}
			}
			maps.Copy(files, c.attributes)
			code, git := newDiskRepo(t)
			setRef(t, git.Storer, "refs/heads/main", commitAt(t, git.Storer, 1, files))
			got, err := NewLanguageService(code, nil).Composition(t.Context(), &model.Repository{OwnerName: "o", Name: "r"}, "main")
			if err != nil || !maps.Equal(got, c.want) {
				t.Errorf("got %v, %v, want %v", got, err, c.want)
			}
		})
	}
}

func TestComposition_ChangesWithOnlyGitattributes(t *testing.T) {
	t.Parallel()
	code, git := newDiskRepo(t)
	svc, repo := NewLanguageService(code, nil), &model.Repository{OwnerName: "o", Name: "r"}
	files := map[string]string{"a.go": "12", "b.py": "1"}
	first := commitAt(t, git.Storer, 1, files)
	setRef(t, git.Storer, "refs/heads/main", first)
	if top, err := svc.TopLanguageFor(t.Context(), repo, "main"); err != nil || top != "Go" {
		t.Fatalf("top = %q, %v", top, err)
	}
	files[".gitattributes"] = "*.go linguist-generated"
	setRef(t, git.Storer, "refs/heads/main", commitAt(t, git.Storer, 2, files, first))
	if top, err := svc.TopLanguageFor(t.Context(), repo, "main"); err != nil || top != "Python" {
		t.Errorf("top = %q, %v, want Python", top, err)
	}
}
