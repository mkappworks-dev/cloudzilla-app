package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestBodyMentions_LinkedOnFirstLoad(t *testing.T) {
	e := newGitMetaEnv(t)
	mention := "@" + e.writer.name
	link := fmt.Sprintf(`<a href="/%s" class="mention">%s</a>`, e.writer.name, mention)

	issueID, issueN := e.seedIssue(t, "mentions", "open")
	pullID, pullN := e.seedPull(t, "mentions", "open")
	var discN int
	var discID int64
	if err := e.db.QueryRow(`INSERT INTO discussions (repo_id, category_id, number, title, body, author_id, author_name)
		VALUES ($1, (SELECT MIN(id) FROM discussion_categories), 1, 'idea', $2, $3, $4) RETURNING id, number`,
		e.repoID, "cc "+mention, e.owner.id, e.owner.name).Scan(&discID, &discN); err != nil {
		t.Fatalf("seed discussion: %v", err)
	}
	if _, err := e.db.Exec(`INSERT INTO discussion_replies (discussion_id, author_id, author_name, body) VALUES ($1, $2, $3, $4)`,
		discID, e.owner.id, e.owner.name, "reply @"+e.owner.name); err != nil {
		t.Fatalf("seed reply: %v", err)
	}
	e.pagesSQL(t, `UPDATE issues SET body = $2 WHERE id = $1`, issueID, "cc "+mention)
	e.pagesSQL(t, `UPDATE pull_requests SET body = $2 WHERE id = $1`, pullID, "cc "+mention)

	for name, path := range map[string]string{
		"issue":      e.pagePath("/issues/%d", issueN),
		"pull":       e.pagePath("/pulls/%d", pullN),
		"discussion": e.pagePath("/discussions/%d", discN),
	} {
		t.Run(name, func(t *testing.T) {
			rr := e.page(t, path, e.owner.token, false)
			wantStatus(t, rr, 200)
			bodyHas(t, rr, link)
			if name == "discussion" {
				bodyHas(t, rr, fmt.Sprintf(`<a href="/%[1]s" class="mention">@%[1]s</a>`, e.owner.name))
			}
		})
	}
}

func TestBodyMentions_ReleasesWikiAndLineComments(t *testing.T) {
	e := newGitMetaEnv(t)
	mention := "@" + e.writer.name
	link := fmt.Sprintf(`<a href="/%s" class="mention">%s</a>`, e.writer.name, mention)

	relID := e.seedRelease(t, "v1.0.0", false, false)
	e.pagesSQL(t, `UPDATE releases SET body = $2 WHERE id = $1`, relID, "thanks "+mention)
	for name, path := range map[string]string{
		"release list": e.pagePath("/releases"),
		"release tag":  e.pagePath("/releases/tag/v1.0.0"),
	} {
		t.Run(name, func(t *testing.T) {
			rr := e.page(t, path, e.owner.token, false)
			wantStatus(t, rr, http.StatusOK)
			bodyHas(t, rr, link)
		})
	}

	t.Run("wiki", func(t *testing.T) {
		rr := e.do(t, metaReq{method: http.MethodPost, target: "/api/v1/repos/" + e.owner.name + "/" + e.repoName + "/wiki/Home",
			token: e.owner.token, form: url.Values{"content": {"hi " + mention}}})
		wantStatus(t, rr, http.StatusSeeOther)
		rr = e.page(t, e.pagePath("/wiki/Home"), e.owner.token, false)
		wantStatus(t, rr, http.StatusOK)
		bodyHas(t, rr, link)
	})

	t.Run("pull line comment", func(t *testing.T) {
		author := service.GitAuthor{Name: e.owner.name, Email: e.owner.name + "@test.invalid"}
		if _, err := e.svc.Code.CommitFile(context.Background(), service.FullViewOf(e.owner.name, e.repoName), "feature", "a.txt", []byte("one\n"), author, "init"); err != nil {
			t.Fatalf("CommitFile: %v", err)
		}
		_, n := e.seedPull(t, "lines", "open")
		c, err := e.svc.PullLineComment.Create(context.Background(), e.owner.name, e.repoName, n, e.owner.id, e.owner.name, 0, "a.txt", "right", 0, 1, "note")
		if err != nil {
			t.Fatalf("PullLineComment.Create: %v", err)
		}
		rr := e.do(t, metaReq{method: http.MethodPatch, target: e.path("/pulls/%d/line_comments/%d", n, c.ID), token: e.owner.token,
			form: url.Values{"body": {"see " + mention}}, htmx: true})
		wantStatus(t, rr, http.StatusOK)
		bodyHas(t, rr, link)
	})
}
