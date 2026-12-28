package seed

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

var DefaultLabels = []struct{ Name, Color, Description string }{
	{"bug", "#d73a4a", "Something isn't working"},
	{"enhancement", "#a2eeef", "New feature or request"},
	{"documentation", "#0075ca", "Improvements or additions to documentation"},
	{"good first issue", "#7057ff", "Good for newcomers"},
	{"help wanted", "#008672", "Extra attention is needed"},
	{"question", "#d876e3", "Further information is requested"},
}

func (s *seeder) reactors(r *seedRepo, n int) []*person {
	if r.Private {
		return s.sample(r.readers, n)
	}
	return s.sample(s.people, n)
}

func (s *seeder) mention(r *seedRepo, author *person) string {
	if !chance(s.rng, 0.2) {
		return ""
	}
	if p := pick(s.rng, r.contributors); p.ID != author.ID {
		return p.Username
	}
	return ""
}

func (s *seeder) discuss(r *seedRepo, max int, create func(p *person, body string) (*model.Comment, error)) error {
	for range s.rng.IntN(max + 1) {
		p := s.visitor(r)
		c, err := create(p, commentBody(s.rng, s.mention(r, p)))
		if err != nil {
			return err
		}
		s.report.Comments++
		err = s.react(s.reactors(r, s.rng.IntN(3)), func(uid int64, emoji string) (bool, error) {
			return s.svcs.Reaction.Toggle(s.ctx, r.Repository, uid, c.ID, emoji)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *seeder) seedIssues() error {
	for _, r := range s.repos {
		for _, l := range DefaultLabels {
			label, err := s.svcs.Label.Create(s.ctx, r.OwnerName, r.Name, l.Name, l.Color, l.Description)
			if err != nil {
				return err
			}
			r.labels = append(r.labels, label)
		}
		for i := range int(r.weight*3) + s.rng.IntN(2) {
			due := s.opts.Now.AddDate(0, 0, s.rng.IntN(120)-30)
			m, err := s.svcs.Milestone.Create(s.ctx, r.OwnerName, r.Name,
				fmt.Sprintf("v0.%d", len(r.history.Tags)+i+1), "Planned work for the next release.", &due)
			if err != nil {
				return err
			}
			r.milestones = append(r.milestones, m)
		}
		closedMilestone := len(r.milestones) > 1 && chance(s.rng, 0.5)
		if closedMilestone {
			if _, err := s.svcs.Milestone.Close(s.ctx, r.OwnerName, r.Name, r.milestones[0].Number, nil); err != nil {
				return err
			}
		}

		for range int(r.weight*25) + s.rng.IntN(4) {
			if err := s.seedIssue(r); err != nil {
				return fmt.Errorf("%s/%s: %w", r.OwnerName, r.Name, err)
			}
		}
		// The random assignment above can leave a closed milestone empty.
		if closedMilestone && len(r.issues) > 0 {
			if err := s.svcs.Milestone.SetIssue(s.ctx, r.issues[0].ID, &r.milestones[0].ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *seeder) seedIssue(r *seedRepo) error {
	author := s.visitor(r)
	visibility := "public"
	if containsPerson(r.contributors, author) && chance(s.rng, 0.05) {
		visibility = "private"
	}
	issue, err := s.svcs.Issue.Create(s.ctx, r.OwnerName, r.Name, author.ID,
		fill(s.rng, pick(s.rng, issueTemplates)), issueBody(s.rng, r.langs[0]), visibility)
	if err != nil {
		return err
	}
	r.issues = append(r.issues, issue)
	s.report.Issues++
	s.event(author, r, model.EventIssueOpened, map[string]any{"number": issue.Number, "title": issue.Title})

	for _, i := range s.rng.Perm(len(r.labels))[:s.rng.IntN(3)] {
		if err := s.svcs.Label.AddToIssue(s.ctx, r.OwnerName, r.Name, issue.Number, r.labels[i].ID); err != nil {
			return err
		}
	}
	if chance(s.rng, 0.4) {
		if err := s.svcs.Assignee.AddToIssue(s.ctx, r.OwnerName, r.Name, issue.Number, pick(s.rng, r.contributors).Username, author.ID, author.Username); err != nil {
			return err
		}
	}
	if len(r.milestones) > 0 && chance(s.rng, 0.3) {
		if err := s.svcs.Milestone.SetIssue(s.ctx, issue.ID, &pick(s.rng, r.milestones).ID); err != nil {
			return err
		}
	}

	if chance(s.rng, 0.75) {
		priority := pick(s.rng, []string{"P0", "P1", "P2", "P3"})
		if _, err := s.svcs.Issue.SetPriority(s.ctx, r.OwnerName, r.Name, issue.Number, &priority); err != nil {
			return err
		}
	}

	err = s.discuss(r, 1+int(r.weight*8), func(p *person, body string) (*model.Comment, error) {
		c, err := s.svcs.Comment.CreateForIssue(s.ctx, *r.Repository, issue.ID, issue.Number, p.ID, p.Username, body)
		if err != nil {
			return nil, err
		}
		s.svcs.Notification.NotifyIssueComment(s.ctx, *r.Repository, *issue, p.ID, p.Username)
		s.event(p, r, model.EventComment, map[string]any{"number": issue.Number, "kind": "issue", "body": body})
		return c, nil
	})
	if err != nil {
		return err
	}

	if chance(s.rng, 0.35) {
		closer := pick(s.rng, r.contributors)
		closed, err := s.svcs.Issue.SetState(s.ctx, r.OwnerName, r.Name, issue.Number, model.IssueStateClosed, closer.ID, closer.Username)
		if err != nil {
			return err
		}
		s.svcs.Notification.NotifyIssueStateChange(s.ctx, *r.Repository, *closed, closer.ID, closer.Username)
		s.event(closer, r, model.EventIssueClosed, map[string]any{"number": issue.Number, "title": issue.Title})
	}
	return nil
}

func pullBody(f featureResult, closes *model.Issue) string {
	var b strings.Builder
	b.WriteString("## Summary\n\n" + f.Title + ".\n\n## Changes\n\n")
	seen := map[string]bool{}
	for _, h := range f.Hunks {
		if !seen[h.Path] {
			seen[h.Path] = true
			b.WriteString("- `" + h.Path + "`\n")
		}
	}
	if closes != nil {
		fmt.Fprintf(&b, "\nCloses #%d\n", closes.Number)
	}
	return b.String()
}

func (s *seeder) reviewState(f featureResult, closed bool) string {
	switch {
	case f.Merge:
		return pick(s.rng, []string{"approved", "approved", "approved", "commented"})
	case closed:
		return pick(s.rng, []string{"changes_requested", "commented"})
	}
	return pick(s.rng, []string{"approved", "changes_requested", "commented"})
}

func (s *seeder) seedPulls() error {
	for _, r := range s.repos {
		for _, f := range r.history.Features {
			if err := s.seedPull(r, f); err != nil {
				return fmt.Errorf("%s/%s %s: %w", r.OwnerName, r.Name, f.Branch, err)
			}
		}
	}
	return nil
}

func (s *seeder) seedPull(r *seedRepo, f featureResult) error {
	author := r.contributors[f.Author]
	outcome := model.PRStateOpen
	draft := false
	switch roll := s.rng.Float64(); {
	case f.Merge:
		outcome = model.PRStateMerged
	case roll < 0.3:
		outcome = model.PRStateClosed
	case roll < 0.5:
		draft = true
	}
	var closes *model.Issue
	if len(r.issues) > 0 && chance(s.rng, 0.3) {
		closes = pick(s.rng, r.issues)
	}

	var pr *model.PullRequest
	var err error
	if outcome == model.PRStateMerged {
		pr, err = s.svcs.Pull.CreateLanded(s.ctx, r.OwnerName, r.Name, author.ID, f.Title, pullBody(f, closes), f.Branch, "main")
	} else {
		pr, err = s.svcs.Pull.Create(s.ctx, r.OwnerName, r.Name, author.ID, f.Title, pullBody(f, closes), f.Branch, "main", draft, nil)
	}
	if err != nil {
		return err
	}
	s.report.Pulls++
	r.pulls = append(r.pulls, pr)
	s.event(author, r, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})
	if err := s.svcs.Assignee.AddToPull(s.ctx, r.OwnerName, r.Name, pr.Number, author.Username, author.ID, author.Username); err != nil {
		return err
	}
	if len(r.milestones) > 0 && chance(s.rng, 0.25) {
		if err := s.svcs.Milestone.SetPull(s.ctx, pr.ID, &pick(s.rng, r.milestones).ID); err != nil {
			return err
		}
	}
	if chance(s.rng, 0.6) {
		if err := s.svcs.Label.AddToPull(s.ctx, r.OwnerName, r.Name, pr.Number, pick(s.rng, r.labels[:2]).ID); err != nil {
			return err
		}
	}

	reviewers := s.sample(r.contributors, 1+s.rng.IntN(3), author)
	for _, rv := range reviewers {
		state := s.reviewState(f, outcome == model.PRStateClosed)
		if _, err := s.svcs.PullReview.SubmitReview(s.ctx, r.OwnerName, r.Name, pr.Number, rv.ID, rv.Username, state, pick(s.rng, reviewBodies[state]), ""); err != nil {
			return err
		}
		s.svcs.Notification.NotifyPRReview(s.ctx, *r.Repository, *pr, rv.ID, rv.Username)
	}
	// After a merge the PR diff is empty, so only unmerged PRs get line comments.
	if outcome != model.PRStateMerged && len(reviewers) > 0 {
		for range s.rng.IntN(4) {
			h := pick(s.rng, f.Hunks)
			i := s.rng.IntN(len(h.Lines))
			body := pick(s.rng, lineCommentBodies)
			if line := h.Lines[i]; strings.Contains(line, "item") && chance(s.rng, 0.5) {
				body = "Clearer name?\n```suggestion\n" + strings.ReplaceAll(line, "item", "entry") + "\n```"
			}
			rv := pick(s.rng, reviewers)
			if _, err := s.svcs.PullLineComment.Create(s.ctx, r.OwnerName, r.Name, pr.Number, rv.ID, rv.Username, 0, h.Path, "right", 0, h.Start+i, body); err != nil {
				return err
			}
			s.report.Comments++
		}
	}

	err = s.discuss(r, 3, func(p *person, body string) (*model.Comment, error) {
		c, err := s.svcs.Comment.CreateForPull(s.ctx, *r.Repository, pr.ID, pr.Number, p.ID, p.Username, body)
		if err != nil {
			return nil, err
		}
		s.svcs.Notification.NotifyPRComment(s.ctx, *r.Repository, *pr, p.ID, p.Username)
		s.event(p, r, model.EventComment, map[string]any{"number": pr.Number, "kind": "pull", "body": body})
		return c, nil
	})
	if err != nil {
		return err
	}

	if outcome == model.PRStateOpen {
		return nil
	}
	actor := r.owners[0]
	done, err := s.svcs.Pull.SetState(s.ctx, r.OwnerName, r.Name, pr.Number, outcome, actor.ID)
	if err != nil {
		return err
	}
	pullEvent, feedEvent, detail := model.PullEventClosed, model.EventPRClosed, ""
	if outcome == model.PRStateMerged {
		pullEvent, feedEvent, detail = model.PullEventMerged, model.EventPRMerged, strconv.Itoa(max(f.Commits, 1))
		if err := s.svcs.Pull.RecordMergedRange(s.ctx, done.ID, f.MergeBase.String(), f.Tip.String()); err != nil {
			return err
		}
		if err := s.svcs.Pull.RecordMergedCommit(s.ctx, done.ID, f.MergeCommit.String()); err != nil {
			return err
		}
	}
	if err := s.svcs.PullEvent.Record(s.ctx, pr.ID, actor.ID, actor.Username, pullEvent, detail); err != nil {
		return err
	}
	s.svcs.Notification.NotifyPRStateChange(s.ctx, *r.Repository, *done, actor.ID, actor.Username)
	s.event(actor, r, feedEvent, map[string]any{"number": pr.Number, "title": pr.Title})
	return nil
}

func (s *seeder) seedDiscussions() error {
	categories, err := s.svcs.Discussion.ListCategories(s.ctx)
	if err != nil || len(categories) == 0 {
		return fmt.Errorf("no discussion categories (err %v)", err)
	}
	// Visitors start most of them, which the default level keeps to people with write access.
	open := model.DefaultContributionLevels()
	open.Discussions = model.ContributionEveryone
	for _, r := range s.repos {
		if err := s.svcs.Contribution.SetLevels(s.ctx, r.ID, open); err != nil {
			return err
		}
		if !chance(s.rng, 0.25+r.weight*0.5) {
			continue
		}
		for range 1 + int(r.weight*6) {
			cat := pick(s.rng, categories)
			titles, ok := discussionTitles[cat.Name]
			if !ok {
				titles = discussionTitles["General"]
			}
			author := s.visitor(r)
			if cat.Name == "Announcements" {
				author = r.owners[0]
			}
			title := strings.ReplaceAll(fill(s.rng, pick(s.rng, titles)), "{repo}", r.Name)
			d, err := s.svcs.Discussion.Create(s.ctx, r.OwnerName, r.Name, author.ID, author.Username, cat.ID, title,
				"I've been thinking about this for a while. "+pick(s.rng, commentBodies))
			if err != nil {
				return err
			}
			s.report.Discussions++

			var replies []*model.DiscussionReply
			for range s.rng.IntN(6) {
				p := s.visitor(r)
				var parent *int64
				if len(replies) > 0 && chance(s.rng, 0.3) {
					parent = &pick(s.rng, replies).ID
				}
				reply, err := s.svcs.Discussion.CreateReply(s.ctx, *d, p.ID, p.Username, commentBody(s.rng, s.mention(r, p)), parent)
				if err != nil {
					return err
				}
				replies = append(replies, reply)
				s.svcs.Notification.NotifyDiscussionReply(s.ctx, *r.Repository, *d, p.ID, p.Username)
				err = s.react(s.reactors(r, s.rng.IntN(3)), func(uid int64, emoji string) (bool, error) {
					return s.svcs.Reaction.ToggleReply(s.ctx, r.Repository, uid, reply.ID, emoji)
				})
				if err != nil {
					return err
				}
			}
			if cat.Name == "Q&A" && len(replies) > 0 && chance(s.rng, 0.6) {
				if err := s.svcs.Discussion.SetAnswer(s.ctx, d.ID, &replies[0].ID); err != nil {
					return err
				}
			}
			err = s.react(s.reactors(r, s.rng.IntN(5)), func(uid int64, emoji string) (bool, error) {
				return s.svcs.Reaction.ToggleDiscussion(s.ctx, r.Repository, uid, d.ID, emoji)
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *seeder) seedReleases() error {
	for _, r := range s.repos {
		for i, t := range r.history.Tags {
			notes := "## What's changed\n\n- " + strings.Join(t.Notes, "\n- ") + "\n"
			pre := i == len(r.history.Tags)-1 && strings.HasPrefix(t.Name, "v0.") && chance(s.rng, 0.3)
			author := r.owners[0]
			rel, err := s.svcs.Release.Create(s.ctx, service.FullView(r.Repository), r.OwnerName, r.Name, t.Name, "", t.Name, notes, pre, false, author.ID)
			if err != nil {
				return fmt.Errorf("%s/%s %s: %w", r.OwnerName, r.Name, t.Name, err)
			}
			s.report.Releases++
			if i == len(r.history.Tags)-1 {
				if err := s.attachAssets(r, rel); err != nil {
					return err
				}
			}
			s.event(author, r, model.EventReleasePublished, map[string]any{"tag": rel.TagName, "name": rel.Name})
		}
		// Random tags rarely yield a prerelease or a draft.
		if err := s.seedUpcomingReleases(r); err != nil {
			return err
		}
	}
	return nil
}

func (s *seeder) seedUpcomingReleases(r *seedRepo) error {
	author := r.owners[0]
	for _, u := range []struct {
		tag, notes string
		draft      bool
	}{
		{"v9.0.0-rc.1", "Release candidate for the next major version.", false},
		{"v9.0.0", "Draft notes for the next major version.", true},
	} {
		if _, err := s.svcs.Release.Create(s.ctx, service.FullView(r.Repository), r.OwnerName, r.Name, u.tag, "", u.tag, u.notes, !u.draft, u.draft, author.ID); err != nil {
			return fmt.Errorf("%s/%s %s: %w", r.OwnerName, r.Name, u.tag, err)
		}
		s.report.Releases++
	}
	return nil
}

func (s *seeder) seedSocial() error {
	if len(s.repos) == 0 {
		return nil
	}
	starred := map[[2]int64]bool{}
	for _, p := range s.people {
		for range s.rng.IntN(30) {
			r := pick(s.rng, s.repos)
			if s.rng.Float64() > r.weight+0.15 || !r.canRead(p) || starred[[2]int64{p.ID, r.ID}] {
				continue
			}
			starred[[2]int64{p.ID, r.ID}] = true
			if err := s.svcs.Star.Star(s.ctx, r.OwnerName, r.Name, p.ID); err != nil {
				return err
			}
			s.report.Stars++
			s.event(p, r, model.EventStar, map[string]any{})
			if chance(s.rng, 0.3) {
				level := pick(s.rng, []string{model.WatchLevelWatching, model.WatchLevelReleasesOnly})
				if err := s.svcs.Watch.Watch(s.ctx, r.OwnerName, r.Name, p.ID, level); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *seeder) seedGists() error {
	for range max(s.opts.Users/2, 1) {
		p := s.person()
		lang := pick(s.rng, languages)
		var files []model.GistFile
		names := map[string]bool{}
		for range 1 + s.rng.IntN(3) {
			id := ident(s.rng)
			name := id.snake() + lang.Ext
			if names[name] {
				continue
			}
			names[name] = true
			files = append(files, model.GistFile{Filename: name, Content: lang.header + lang.block(s.rng, id)})
		}
		desc := fill(s.rng, pick(s.rng, gistDescriptions))
		if _, err := s.svcs.Gist.Create(s.ctx, p.ID, p.Username, desc, chance(s.rng, 0.8), files); err != nil {
			return err
		}
		s.report.Gists++
	}
	return s.seedGistShapes()
}

// What random gists rarely show: two with one description, one without any, a private one, and a starred gist with
// comments and a fork.
func (s *seeder) seedGistShapes() error {
	admin, other := s.people[0], s.people[len(s.people)-1]
	file := func(name, content string) model.GistFile { return model.GistFile{Filename: name, Content: content} }
	var shared *model.Gist
	for _, g := range []struct {
		by          *person
		description string
		public      bool
		files       []model.GistFile
	}{
		{admin, "Quick flush helper", true, []model.GistFile{file("flush_cache.sh", "#!/bin/sh\nredis-cli FLUSHDB\n")}},
		{admin, "Quick flush helper", true, []model.GistFile{file("flush_queue.py", "def flush(queue):\n    while queue:\n        queue.pop()\n")}},
		{admin, "", true, []model.GistFile{file("backup.sql", "SELECT pg_backup_start('nightly');\n"), file("notes.md", "# Notes\n\nRun it before the nightly job.\n")}},
		{admin, "Release checklist draft", false, []model.GistFile{file("checklist.md", "- [x] Changelog\n- [ ] Tag\n- [ ] Announce\n")}},
		{other, "Retry with a growing delay", true, []model.GistFile{file("retry.go", "package retry\n\nfunc delay(attempt int) int { return 100 << attempt }\n"), file("README.md", "# Retry\n\nDoubles the delay after every attempt.\n")}},
	} {
		created, err := s.svcs.Gist.Create(s.ctx, g.by.ID, g.by.Username, g.description, g.public, g.files)
		if err != nil {
			return err
		}
		s.report.Gists++
		shared = created
	}
	for _, p := range s.sample(s.people, 5, other) {
		if _, err := s.svcs.Gist.SetStar(s.ctx, shared.ID, p.ID, true); err != nil {
			return err
		}
	}
	for _, c := range []struct {
		by   *person
		body string
	}{
		{admin, "Should there be an upper limit? Ten attempts already wait for over a minute."},
		{other, "Good point. I stop after **six**."},
	} {
		if _, err := s.svcs.Gist.Comment(s.ctx, shared.ID, c.by.ID, c.by.Username, c.body); err != nil {
			return err
		}
	}
	if other.ID == admin.ID {
		return nil
	}
	if _, err := s.svcs.Gist.Fork(s.ctx, shared.ID, admin.ID, admin.Username); err != nil {
		return err
	}
	s.report.Gists++
	return nil
}
