package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (p *pullProject) addTalk(t *testing.T, provider string, alsoAdd ...string) (first, second string) {
	t.Helper()
	repo := p.open(t)
	client := testutil.NewPushClient(t, repo)
	one := client.Commit(plumbing.NewHash(p.root), map[string]string{"7.txt": "one\ntwo\ngone\n", "README.md": "hello\n"}, "first")
	files := map[string]string{"7.txt": "zero\none\ntwo\nthree\n"}
	for i, content := range alsoAdd {
		files[fmt.Sprintf("more-%d.txt", i)] = content
	}
	two := client.Commit(one, files, "second")
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	p.heads[7] = two.String()
	setRef(t, repo.Storer, "refs/heads/feature-7", plumbing.NewHash(p.heads[7]))
	if provider == model.ImportProviderGitLab {
		p.gitlabTalk(one.String(), two.String())
	} else {
		p.githubTalk(one.String(), two.String())
	}
	return one.String(), two.String()
}

const gone = "0123456789012345678901234567890123456789"

func (p *pullProject) githubTalk(one, two string) {
	p.github()
	review := func(id int, user obj, state, body, commit string, d int) obj {
		return obj{"id": id, "user": user, "state": state, "body": body, "commit_id": commit, "submitted_at": day(d), "html_url": fmt.Sprintf("%s/octo/rocket/pull/7#r%d", p.URL, id)}
	}
	bob, carol := ghUser(2, "octo-bob"), ghUser(3, "octo-carol")
	p.Set(ghRepo+"/pulls/7/reviews", []obj{
		review(1, bob, "CHANGES_REQUESTED", "Not yet", one, 8), review(2, carol, "COMMENTED", "Hm", one, 9), review(3, bob, "APPROVED", "Good now", two, 10),
		review(4, bob, "COMMENTED", "By the way", two, 11), review(5, ghUser(1, "octo-alice"), "COMMENTED", "", two, 11), review(6, bob, "PENDING", "draft", two, 11),
		review(7, carol, "APPROVED", "", two, 12),
	})
	comment := func(id, reply int, user obj, body string, extra obj) obj {
		c := obj{"id": id, "user": user, "body": body, "path": "7.txt", "side": "RIGHT", "commit_id": two, "created_at": day(id % 100), "updated_at": day(id % 100), "pull_request_review_id": 1}
		if reply != 0 {
			c["in_reply_to_id"] = reply
		}
		return merged(c, extra)
	}
	p.Set(ghRepo+"/pulls/7/comments", []obj{
		comment(309, 0, bob, "```suggestion\n2\n```", obj{"line": 3, "start_line": 2}),
		comment(310, 309, ghUser(1, "octo-alice"), "Why?", nil),
		comment(311, 0, carol, "Old remark", obj{"line": nil, "original_line": 3, "original_commit_id": one}),
		comment(312, 0, carol, "Lost", obj{"line": 2, "commit_id": gone}),
		comment(313, 0, carol, "Before", obj{"path": "README.md", "side": "LEFT", "line": 1}),
		comment(314, 0, carol, "All of it", obj{"line": nil, "subject_type": "file"}),
	})
	p.Handle("/api/graphql", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "reviewThreads") {
			_, _ = w.Write([]byte(`{"data":{"repository":{"pinnedIssues":{"nodes":[]}}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[{"isResolved":true,"resolvedBy":{"login":"octo-carol","databaseId":3},"comments":{"nodes":[{"databaseId":309}]}}]}}}}}`))
	}))
}

func (p *pullProject) gitlabTalk(one, two string) {
	p.gitlab()
	bob, carol := glUser(2, "octo-bob"), glUser(3, "octo-carol")
	p.Set(glRepo+"/merge_requests/7/approvals", obj{"approved_by": []obj{{"user": bob, "approved_at": day(10)}, {"user": carol, "approved_at": day(12)}}})
	note := func(id int, user obj, body string, position, extra obj) obj {
		n := obj{"id": id, "author": user, "body": body, "created_at": day(id % 100), "updated_at": day(id % 100)}
		if position != nil {
			n["position"] = merged(obj{"base_sha": p.root, "head_sha": two, "old_path": "7.txt", "new_path": "7.txt"}, position)
		}
		return merged(n, extra)
	}
	thread := func(id string, notes ...obj) obj { return obj{"id": id, "notes": notes} }
	p.Set(glRepo+"/merge_requests/7/discussions", []obj{
		thread("general", note(301, bob, "Nice", nil, nil), note(302, carol, "Just us", nil, obj{"internal": true}), note(303, bob, "approved this merge request", nil, obj{"system": true})),
		thread("a", note(309, bob, "```suggestion\n2\n```", obj{"head_sha": one, "new_line": 2, "line_range": obj{"start": obj{"new_line": 1}}},
			obj{"resolved": true, "resolved_by": carol, "resolved_at": day(15)}), note(310, glUser(1, "octo-alice"), "Why?", nil, nil)),
		thread("b", note(311, carol, "Old remark", obj{"head_sha": one, "new_line": 3}, nil)),
		thread("c", note(312, carol, "Lost", obj{"head_sha": gone, "new_line": 2}, nil)),
		thread("d", note(313, carol, "Before", obj{"old_path": "README.md", "new_path": "README.md", "old_line": 1}, nil)),
		thread("e", note(314, carol, "All of it", obj{"position_type": "file"}, nil)),
	})
}

const (
	reviewRows = `SELECT split_part(author_name, '@', 1), author_id = ghost_user_id(), state, body, to_char(submitted_at AT TIME ZONE 'UTC', 'MM-DD'), reviewed_at IS NULL
		FROM pull_reviews WHERE repo_id = $1 ORDER BY author_name`
	threadRows = `SELECT t.path, t.diff_side, t.start_line, t.line, t.outdated_at IS NOT NULL, split_part(t.resolved_by_name, '@', 1), COALESCE(to_char(t.resolved_at AT TIME ZONE 'UTC', 'MM-DD'), '-'), t.anchor_blob <> '',
		(SELECT string_agg(split_part(c.author_name, '@', 1) || ': ' || replace(c.body, E'\n', '/'), ', ' ORDER BY c.id) FROM pull_line_comments c WHERE c.thread_id = t.id)
		FROM pull_review_threads t WHERE t.repo_id = $1 ORDER BY t.created_at`
	summaryRows = `SELECT split_part(c.author_name, '@', 1), c.review_state, c.body, c.review_id IS NOT NULL FROM comments c WHERE c.repo_id = $1 AND c.pull_id IS NOT NULL ORDER BY c.created_at, c.id`
)

func TestImport_Reviews(t *testing.T) {
	for _, provider := range []string{model.ImportProviderGitHub, model.ImportProviderGitLab} {
		t.Run(provider, func(t *testing.T) {
			ctx := context.Background()
			f := newImportFixture(t, localImports)
			src := newPullProject(t, provider)
			src.addTalk(t, provider, strings.Repeat("\n", maxDiffLines+1))
			repo := f.importAll(t, src.FakeSource, provider, func(r *ImportRequest) { r.Issues, r.Pulls = false, true })

			good := ""
			if provider == model.ImportProviderGitHub {
				good = "Good now"
				wantRows(t, "summaries", rows(t, f.db, summaryRows, repo), "octo-bob | changes_requested | Not yet | true", "octo-carol | commented | Hm | true",
					"octo-bob | approved | Good now | true", "octo-bob | commented | By the way | true")
				wantRows(t, "problems", rows(t, f.db, itemRows, repo))
			} else {
				wantRows(t, "comments", rows(t, f.db, summaryRows, repo), "octo-bob |  | Nice | false")
				wantRows(t, "problems", rows(t, f.db, itemRows, repo), "comment | 302 | left_out | Internal notes have no place here.")
			}
			wantRows(t, "reviews", rows(t, f.db, reviewRows, repo),
				"octo-bob | true | approved | "+good+" | 01-10 | true", "octo-carol | true | approved |  | 01-12 | true")
			resolved := map[string]string{model.ImportProviderGitHub: "01-10", model.ImportProviderGitLab: "01-15"}[provider]
			wantRows(t, "threads", rows(t, f.db, threadRows, repo),
				"7.txt | right | 2 | 3 | false | octo-carol | "+resolved+" | true | octo-bob: ```suggestion/2/```, octo-alice: Why?",
				"7.txt | right | 0 | 3 | true |  | - | true | octo-carol: Old remark",
				"7.txt | right | 0 | 2 | true |  | - | false | octo-carol: Lost",
				"README.md | left | 0 | 1 | false |  | - | true | octo-carol: Before",
				"7.txt | right | 0 | 1 | false |  | - | true | octo-carol: All of it")
			wantRows(t, "suggestions", rows(t, f.db, `SELECT COUNT(*) FROM pull_line_comments WHERE repo_id = $1 AND is_suggestion`, repo), "0")

			code := NewCodeService(f.git)
			pulls := store.NewPullStore(f.db)
			pr, err := pulls.GetByNumber(ctx, repo, 7)
			if err != nil {
				t.Fatal(err)
			}
			lines := NewPullLineCommentService(store.NewPullLineCommentStore(f.db), store.NewPullReviewThreadStore(f.db), pulls, store.NewRepoStore(f.db), code)
			if _, err := code.GetPullDiff(ctx, FullViewOf(f.user, "rocket"), "main", "feature-7"); !errors.Is(err, ErrDiffTooLarge) {
				t.Fatalf("pull diff: %v, want it too large to show", err)
			}
			files, err := code.PullFiles(ctx, FullViewOf(f.user, "rocket"), "main", "feature-7")
			if err != nil {
				t.Fatal(err)
			}
			before := rows(t, f.db, threadRows, repo)
			if _, err := lines.Reanchor(ctx, f.user, "rocket", pr, files, f.userID); err != nil {
				t.Fatal(err)
			}
			wantRows(t, "threads after opening the Files tab", rows(t, f.db, threadRows, repo), before...)
		})
	}
}

func TestImport_AClaimersOwnReviewStays(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := newPullProject(t, model.ImportProviderGitHub)
	src.addTalk(t, model.ImportProviderGitHub)
	bob := testutil.SeedUser(t, f.db, testutil.UniqueSuffix(t))
	reviews := store.NewPullReviewStore(f.db)
	own := false
	src.Before(func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != ghRepo+"/pulls/7/reviews" || own {
			return false
		}
		own = true
		testutil.Exec(t, f.db, `UPDATE imported_authors a SET claimed_by = $1 FROM repositories r WHERE r.id = a.repo_id AND r.owner_id = $2 AND a.login = 'octo-bob'`, bob, f.userID)
		var pull, repo int64
		if err := f.db.QueryRow(`SELECT p.id, p.repo_id FROM pull_requests p JOIN repositories r ON r.id = p.repo_id WHERE r.owner_id = $1 AND p.number = 7`, f.userID).Scan(&pull, &repo); err != nil {
			t.Error(err)
		}
		if err := reviews.Upsert(ctx, &model.PullReview{PullID: pull, RepoID: repo, AuthorID: bob, AuthorName: "local-bob", State: model.PRReviewChangesRequested, Body: "mine"}); err != nil {
			t.Error(err)
		}
		return false
	})
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { r.Issues, r.Pulls = false, true })
	wantRows(t, "reviews", rows(t, f.db, reviewRows, repo), "local-bob | false | changes_requested | mine | "+rows(t, f.db, `SELECT to_char(NOW() AT TIME ZONE 'UTC', 'MM-DD')`)[0]+" | false",
		"octo-bob | true | approved | Good now | 01-10 | true", "octo-carol | true | approved |  | 01-12 | true")
}
