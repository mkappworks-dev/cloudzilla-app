package seed

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type label struct{ name, color, description string }

var showcaseLabels = []label{
	{"performance", "#fbca04", "Speed, memory and query cost"},
	{"security", "#b60205", "Affects access or data safety"},
	{"design", "#5319e7", "Needs a visual decision"},
}

type topicText struct{ title, body string }

type story struct {
	area                                  string
	bug, slow, feature, doc, choice, done topicText
}

var stories = []story{
	{
		area:    "export",
		bug:     topicText{"Export drops the last row", "Exporting 101 rows gives a file with 100."},
		slow:    topicText{"Large exports use 2 GB of memory", "Every row is kept in memory until the file is complete."},
		feature: topicText{"Schedule an export", "Create the same file every Monday and keep the last five."},
		doc:     topicText{"List every column in the export", "Readers cannot tell what the short column names mean."},
		choice:  topicText{"Which file format should be the default?", "CSV opens everywhere. JSON keeps the types."},
		done:    topicText{"Show progress while exporting", "People started the export twice because nothing moved."},
	},
	{
		area:    "sync",
		bug:     topicText{"Sync stops at 99%", "The last batch is never saved when it is smaller than the others."},
		slow:    topicText{"First sync takes 40 minutes", "Items are fetched one after another."},
		feature: topicText{"Pause and resume a sync", "Continue from the last saved item after a restart."},
		doc:     topicText{"Explain what a sync overwrites", "Nobody is sure if local edits are kept."},
		choice:  topicText{"How often should we sync?", "Every five minutes is fresh. Every hour is kinder to the other server."},
		done:    topicText{"Retry when the connection drops", "One lost packet used to cancel the whole sync."},
	},
	{
		area:    "search",
		bug:     topicText{"Search ignores quoted phrases", "`\"connection reset\"` returns every page with either word."},
		slow:    topicText{"First search after a change takes 8 seconds", "The index is rebuilt while the reader waits."},
		feature: topicText{"Save a search", "Give a search a name and open it again from the menu."},
		doc:     topicText{"Write a page about search filters", "The filters work, but only people who read the code know them."},
		choice:  topicText{"Should search include closed items?", "Including them helps to find old answers but makes the list longer."},
		done:    topicText{"Highlight the words that matched", "It was hard to see why a result was in the list."},
	},
	{
		area:    "alerts",
		bug:     topicText{"The same alert is sent twice after a restart", "Sent alerts are only kept in memory."},
		slow:    topicText{"Reading old logs delays new alerts", "A 3 GB file stops live reading for eight minutes."},
		feature: topicText{"Quiet hours for low-priority alerts", "Hold them until 08:00 in the reader's own time zone."},
		doc:     topicText{"Write a guide to choosing limits", "Most alerts are too sensitive because people keep the defaults."},
		choice:  topicText{"One alert per server or per service?", "Per server is precise but noisy. Per service hides which server has the problem."},
		done:    topicText{"Group alerts from one incident", "Forty messages became one with a list."},
	},
	{
		area:    "settings",
		bug:     topicText{"Settings with a # are cut off", "Everything after `#` is read as a comment, also inside quotes."},
		slow:    topicText{"Start-up reads the settings file 200 times", "Each part opens the file again."},
		feature: topicText{"Reload settings without a restart", "Apply the new file when it is valid and keep the old one when it is not."},
		doc:     topicText{"Add an example for every setting", "The list has names and defaults but no examples."},
		choice:  topicText{"Refuse unknown settings?", "It finds typing mistakes, but an old file may stop working."},
		done:    topicText{"Show the line number of a mistake", "The message only said that the file was invalid."},
	},
}

type showcase struct {
	*seeder
	r          *seedRepo
	st         story
	owner      *person
	labels     map[string]int64
	milestones map[string]*model.Milestone
	issues     map[string]*model.Issue
	pulls      map[string]*model.PullRequest
}

// Gives every repository one of each thing its pages can show, with every field set. It runs after the random steps,
// whose gaps stay on purpose: filters such as "no milestone" need something to find.
func (s *seeder) seedShowcase() error {
	for i, r := range s.repos {
		c := &showcase{
			seeder: s, r: r, st: stories[i%len(stories)], owner: r.owners[0],
			labels: map[string]int64{}, milestones: map[string]*model.Milestone{},
			issues: map[string]*model.Issue{}, pulls: map[string]*model.PullRequest{},
		}
		for _, step := range []func() error{c.details, c.seedMilestones, c.seedIssues, c.seedPrivateIssue, c.seedPulls, c.seedConflict, c.seedStacks, c.seedPrivateBranch, c.seedUnopenedBranch, c.seedBoard, c.seedDiscussions, c.seedWiki} {
			if err := step(); err != nil {
				return fmt.Errorf("%s/%s: %w", r.OwnerName, r.Name, err)
			}
		}
	}
	return nil
}

// Small repositories repeat people.
func (c *showcase) crew(i int) *person { return c.r.contributors[i%len(c.r.contributors)] }

func (c *showcase) day(d int) *time.Time {
	t := c.opts.Now.AddDate(0, 0, d)
	return &t
}

func (c *showcase) path(rest string) string {
	return "/" + c.r.OwnerName + "/" + c.r.Name + rest
}

func (c *showcase) details() error {
	r := c.r
	license := pick(c.rng, []string{"MIT", "Apache-2.0", "BSD-3-Clause", "GPL-3.0", "AGPL-3.0"})
	if err := c.svcs.Repo.UpdateMeta(c.ctx, r.ID, c.owner.ID, r.Description, "https://"+r.Name+".example", license); err != nil {
		return err
	}
	for _, l := range r.labels {
		c.labels[l.Name] = l.ID
	}
	for _, l := range showcaseLabels {
		created, err := c.svcs.Label.Create(c.ctx, r.OwnerName, r.Name, l.name, l.color, l.description)
		if err != nil {
			return err
		}
		c.labels[l.name] = created.ID
	}
	return nil
}

func (c *showcase) seedMilestones() error {
	for _, m := range []struct {
		key, title, description string
		due                     *time.Time
	}{
		{"next", "Next release", fmt.Sprintf("What is left before the next version.\n\n- [x] %s\n- [ ] %s\n- [ ] %s\n\nOwner: @%s. See the [project boards](%s).",
			c.st.done.title, c.st.bug.title, c.st.doc.title, c.crew(1).Username, c.path("/projects")), c.day(21)},
		{"late", "Hotfixes", "Fixes promised to early users. **Past its date**, so it shows as overdue.", c.day(-4)},
		{"later", "Someday", "Bigger ideas without a date. The scope is still open.", nil},
		{"done", "First version", "Everything planned was finished and reviewed.", c.day(-45)},
	} {
		created, err := c.svcs.Milestone.Create(c.ctx, c.r.OwnerName, c.r.Name, m.title, m.description, m.due)
		if err != nil {
			return err
		}
		c.milestones[m.key] = created
	}
	return nil
}

func (c *showcase) seedIssues() error {
	r, st := c.r, c.st
	type talk struct {
		by   int
		text string
	}
	for _, i := range []struct {
		key       string
		text      topicText
		more      string
		labels    []string
		milestone string
		priority  string
		closed    string
		talk      []talk
	}{
		{"bug", st.bug, "## Steps\n\n1. Start with the default settings\n2. Repeat the case above\n\n## Expected\n\nIt works the same way every time.\n\n- [x] Reproduced on `main`\n- [ ] Test added",
			[]string{"bug", "help wanted"}, "late", "P0", "",
			[]talk{{1, "I can reproduce it and I am working on a fix."}, {0, "> working on a fix\n\nThank you! I can test it on our setup."}}},
		{"slow", st.slow, "| Items | Now | Goal |\n| ---: | ---: | ---: |\n| 100 | 0.2 s | 0.1 s |\n| 5,000 | 41 s | 2 s |",
			[]string{"performance"}, "next", "P1", "", []talk{{2, "A profile shows most of the time is spent waiting."}}},
		{"feature", st.feature, "## Done when\n\n- [ ] It can be turned on and off\n- [ ] The wiki explains it\n- [ ] Existing setups behave as before",
			[]string{"enhancement", "design"}, "later", "P2", "", []talk{{1, "I would use this every day."}}},
		{"doc", st.doc, "The page belongs in the [wiki](" + c.path("/wiki") + ").",
			[]string{"documentation", "good first issue"}, "next", "P3", "", []talk{{0, "Happy to review the text."}}},
		{"choice", st.choice, "Please answer in the discussion with the same title. This issue is locked.",
			[]string{"question", "security"}, "later", "P3", "", []talk{{2, "I have a slight preference for the simpler option."}}},
		{"done", st.done, "Finished and part of the first version.",
			[]string{"enhancement"}, "done", "P2", "completed", []talk{{1, "Tested, works well."}}},
		{"declined", topicText{"Rewrite " + r.Name + " in another language", "It might be faster and easier to install."}, "No numbers yet.",
			[]string{"question"}, "done", "P3", "not_planned", []talk{{0, "Closing: the time is better spent on the slow parts we already know about."}}},
	} {
		author := c.crew(len(c.issues))
		issue, err := c.svcs.Issue.Create(c.ctx, r.OwnerName, r.Name, author.ID, i.text.title, i.text.body+"\n\n"+i.more, "public")
		if err != nil {
			return err
		}
		c.issues[i.key] = issue
		c.report.Issues++
		c.event(author, r, model.EventIssueOpened, map[string]any{"number": issue.Number, "title": issue.Title})
		for _, l := range i.labels {
			if err := c.svcs.Label.AddToIssue(c.ctx, r.OwnerName, r.Name, issue.Number, c.labels[l]); err != nil {
				return err
			}
		}
		for _, a := range c.sample(r.contributors, 1+c.rng.IntN(2)) {
			if err := c.svcs.Assignee.AddToIssue(c.ctx, r.OwnerName, r.Name, issue.Number, a.Username, author.ID, author.Username); err != nil {
				return err
			}
		}
		if err := c.svcs.Milestone.SetIssue(c.ctx, issue.ID, &c.milestones[i.milestone].ID); err != nil {
			return err
		}
		if _, err := c.svcs.Issue.SetPriority(c.ctx, r.OwnerName, r.Name, issue.Number, &i.priority); err != nil {
			return err
		}
		for _, t := range i.talk {
			p := c.crew(t.by)
			comment, err := c.svcs.Comment.CreateForIssue(c.ctx, *r.Repository, issue.ID, issue.Number, p.ID, p.Username, t.text)
			if err != nil {
				return err
			}
			c.report.Comments++
			if err := c.react(c.reactors(r, 1+c.rng.IntN(3)), func(uid int64, emoji string) (bool, error) {
				return c.svcs.Reaction.Toggle(c.ctx, r.Repository, uid, comment.ID, emoji)
			}); err != nil {
				return err
			}
		}
		if i.closed != "" {
			if _, err := c.svcs.Issue.SetStateWithReason(c.ctx, r.OwnerName, r.Name, issue.Number, model.IssueStateClosed, i.closed, c.owner.ID, c.owner.Username); err != nil {
				return err
			}
		}
	}
	if err := c.svcs.Issue.PinIssue(c.ctx, r.OwnerName, r.Name, c.issues["bug"].Number, c.owner.ID); err != nil {
		return err
	}
	if err := c.svcs.Issue.LockIssue(c.ctx, r.OwnerName, r.Name, c.issues["choice"].Number, c.owner.ID); err != nil {
		return err
	}
	_, err := c.svcs.Milestone.Close(c.ctx, r.OwnerName, r.Name, c.milestones["done"].Number, nil)
	return err
}

// Names a contributor and someone without write access: only the contributor may see it in their inbox.
func (c *showcase) seedPrivateIssue() error {
	r := c.r
	issue, err := c.svcs.Issue.Create(c.ctx, r.OwnerName, r.Name, c.owner.ID, "Rotate the "+c.st.area+" access key",
		"The old key was in a log file. Keep this private until the new key is in use.", "private")
	if err != nil {
		return err
	}
	c.report.Issues++
	if err := c.svcs.Label.AddToIssue(c.ctx, r.OwnerName, r.Name, issue.Number, c.labels["security"]); err != nil {
		return err
	}
	assignee := c.crew(1)
	if err := c.svcs.Assignee.AddToIssue(c.ctx, r.OwnerName, r.Name, issue.Number, assignee.Username, c.owner.ID, c.owner.Username); err != nil {
		return err
	}
	body := "@" + assignee.Username + " can you create the new key?"
	for _, p := range c.sample(c.people, 1, r.contributors...) {
		body += " @" + p.Username + " reported it."
	}
	if _, err := c.svcs.Comment.CreateForIssue(c.ctx, *r.Repository, issue.ID, issue.Number, c.owner.ID, c.owner.Username, body); err != nil {
		return err
	}
	c.report.Comments++
	return nil
}

const (
	noteEmptyLine = 6
	noteLimitLine = 10
	noteTitleLine = 1
)

// Wider than any diff column, to check how wrapped lines look.
const noteLongLine = "    limits = { rows = 100, retries = 3, timeout_seconds = 30, keep_last = 5, notify_on_failure = true, notify_on_success = false, contact = \"the team that owns this page\" }"

func notePage(title string) string {
	return "# " + title + "\n\nThis page describes the change.\n\n1. Read the settings\n2. Check the input\n3. Run the job\n4. Store the result\n\nThe default limit is 100.\n\n" + noteLongLine + "\n"
}

type check struct {
	context, description string
	state                model.CommitStatusState
}

func lowerFirst(s string) string { return strings.ToLower(s[:1]) + s[1:] }

// Merged pull requests come from the backdated history: a merge made here would put a commit dated today on every
// repository's main branch.
func (c *showcase) seedPulls() error {
	r, st := c.r, c.st
	passed := []check{{"tests", "128 tests passed", model.CommitStatusSuccess}, {"lint", "No problems", model.CommitStatusSuccess}}
	for _, p := range []struct {
		key, branch, title, body, label, milestone string
		draft                                      bool
		about                                      topicText
		checks                                     []check
	}{
		{"fix", "fix/" + st.area + "-report", "fix(" + st.area + "): " + lowerFirst(st.bug.title),
			fmt.Sprintf("Closes #%d\n\n## What changed\n\nThe case from the report is now handled.\n\n## Testing\n\n- [x] Steps from the issue\n- [ ] A long run overnight", c.issues["bug"].Number),
			"bug", "late", false, st.bug, append(slices.Clone(passed), check{"docs", "1 broken link", model.CommitStatusFailure})},
		{"doc", "docs/" + st.area + "-guide", "docs: " + lowerFirst(st.doc.title),
			fmt.Sprintf("Part of #%d. The examples are still missing, so this is a draft.", c.issues["doc"].Number),
			"documentation", "next", true, st.doc, append(slices.Clone(passed), check{"docs", "Waiting for a free runner", model.CommitStatusPending})},
		{"attempt", "feat/" + st.area + "-attempt", "feat(" + st.area + "): " + lowerFirst(st.feature.title),
			fmt.Sprintf("First attempt at #%d.", c.issues["feature"].Number),
			"enhancement", "later", false, st.feature, passed},
	} {
		author := c.crew(1 + len(c.pulls))
		file := "docs/notes/" + p.key + ".md"
		ref, err := c.svcs.Code.CommitFileOnNewBranch(c.ctx, service.FullView(c.r.Repository), "main", p.branch, file, []byte(notePage(p.about.title)), author.author, p.title)
		if err != nil {
			return fmt.Errorf("branch %s: %w", p.branch, err)
		}
		pr, err := c.svcs.Pull.Create(c.ctx, r.OwnerName, r.Name, author.ID, p.title, p.body, p.branch, "main", p.draft, nil)
		if err != nil {
			return err
		}
		c.pulls[p.key] = pr
		c.report.Commits++
		c.report.Pulls++
		c.event(author, r, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})
		if err := c.svcs.Label.AddToPull(c.ctx, r.OwnerName, r.Name, pr.Number, c.labels[p.label]); err != nil {
			return err
		}
		if err := c.svcs.Assignee.AddToPull(c.ctx, r.OwnerName, r.Name, pr.Number, author.Username, author.ID, author.Username); err != nil {
			return err
		}
		if err := c.svcs.Milestone.SetPull(c.ctx, pr.ID, &c.milestones[p.milestone].ID); err != nil {
			return err
		}
		var asked []model.User
		for _, u := range c.sample(r.contributors, 3, author) {
			asked = append(asked, *u.User)
		}
		if err := c.svcs.PullReview.RequestReviewers(c.ctx, r.OwnerName, r.Name, pr.Number, author.ID, author.Username, asked); err != nil {
			return err
		}
		for _, k := range p.checks {
			if err := c.svcs.CommitStatus.Upsert(c.ctx, service.FullView(r.Repository), ref.New.String(), &model.CommitStatus{
				State: k.state, Context: k.context, Description: k.description,
				TargetURL: "https://ci.example/" + r.Name + "/" + k.context, CreatorID: c.owner.ID,
			}); err != nil {
				return err
			}
		}
		if p.key == "fix" && len(asked) > 0 {
			if err := c.review(pr, author, asked, file); err != nil {
				return err
			}
		}
	}

	attempt := c.pulls["attempt"]
	if _, err := c.svcs.Comment.CreateForPull(c.ctx, *r.Repository, attempt.ID, attempt.Number, c.owner.ID, c.owner.Username,
		"Closing this. The design needs an answer first."); err != nil {
		return err
	}
	c.report.Comments++
	if _, err := c.svcs.Pull.SetState(c.ctx, r.OwnerName, r.Name, attempt.Number, model.PRStateClosed, c.owner.ID); err != nil {
		return err
	}
	return c.svcs.PullEvent.Record(c.ctx, attempt.ID, c.owner.ID, c.owner.Username, model.PullEventClosed, "")
}

func (c *showcase) review(pr *model.PullRequest, author *person, reviewers []model.User, file string) error {
	r, first := c.r, reviewers[0]
	for _, n := range []struct {
		line        int
		body, reply string
		resolved    bool
	}{
		{noteTitleLine, "Please use the same title as the issue.", "Done.", true},
		{noteEmptyLine, "What happens when the input is empty? Please say so here.",
			fmt.Sprintf("It is skipped, as described in #%d. I will add a sentence.", c.issues["bug"].Number), false},
		{noteLimitLine, "This limit is too low for us.\n\n```suggestion\nThe default limit is 500.\n```", "", false},
	} {
		started, err := c.svcs.PullLineComment.Create(c.ctx, r.OwnerName, r.Name, pr.Number, first.ID, first.Username, 0, file, "right", 0, n.line, n.body)
		if err != nil {
			return err
		}
		c.report.Comments++
		if n.reply != "" {
			if _, err := c.svcs.PullLineComment.Create(c.ctx, r.OwnerName, r.Name, pr.Number, author.ID, author.Username, started.ThreadID, file, "right", 0, n.line, n.reply); err != nil {
				return err
			}
			c.report.Comments++
		}
		if n.resolved {
			if err := c.svcs.PullLineComment.Resolve(c.ctx, started.ThreadID, author.ID, author.Username); err != nil {
				return err
			}
		}
	}
	if _, err := c.svcs.PullReview.SubmitReview(c.ctx, r.OwnerName, r.Name, pr.Number, first.ID, first.Username, "changes_requested",
		"Good start. Please look at the two notes before we merge.", ""); err != nil {
		return err
	}
	if len(reviewers) > 1 {
		second := reviewers[1]
		if _, err := c.svcs.PullReview.SubmitReview(c.ctx, r.OwnerName, r.Name, pr.Number, second.ID, second.Username, "approved", "Works on my machine.", ""); err != nil {
			return err
		}
	}
	if _, err := c.svcs.Comment.CreateForPull(c.ctx, *r.Repository, pr.ID, pr.Number, author.ID, author.Username,
		fmt.Sprintf("Thanks! I will raise the limit and explain the empty case. The speed problem stays in #%d.", c.issues["slow"].Number)); err != nil {
		return err
	}
	c.report.Comments++
	return nil
}

// The base is a release branch, because a conflict with main would need a commit dated today there.
func (c *showcase) seedConflict() error {
	r, area := c.r, c.st.area
	author, base, head := c.crew(1), "release/next", "fix/"+area+"-limits"
	for _, b := range []struct {
		branch, limit string
		by            *person
	}{
		{base, "250", c.owner},
		{head, "500", author},
	} {
		page := strings.Replace(notePage("Limits"), "limit is 100", "limit is "+b.limit, 1)
		if _, err := c.svcs.Code.CommitFileOnNewBranch(c.ctx, service.FullView(c.r.Repository), "main", b.branch, "docs/notes/limits.md", []byte(page),
			b.by.author, "docs: set the default limit to "+b.limit); err != nil {
			return fmt.Errorf("branch %s: %w", b.branch, err)
		}
		c.report.Commits++
	}
	title := "fix(" + area + "): raise the default limit"
	pr, err := c.svcs.Pull.Create(c.ctx, r.OwnerName, r.Name, author.ID, title,
		fmt.Sprintf("Needed for #%d. Both branches change the same line, so this conflicts with `%s`.", c.issues["slow"].Number, base), head, base, false, nil)
	if err != nil {
		return err
	}
	c.report.Pulls++
	c.event(author, r, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})
	return nil
}

// One Stack that can merge up to its draft, which is out of date, and one whose upper pull request needs a restack. The
// owner opens them: a pull request joins a Stack only when its author can write to the repository.
func (c *showcase) seedStacks() error {
	r, prefix, scope := c.r, "stack/"+c.st.area+"-", "("+c.st.area+"): "
	stacked := []struct {
		key, base, title, body string
		draft                  bool
	}{
		{"model", "main", "feat" + scope + "add the data model", "Part 1 of 3.", false},
		{"api", prefix + "model", "feat" + scope + "serve it over the API", "Part 2 of 3.", false},
		{"page", prefix + "api", "feat" + scope + "add the page", "Part 3 of 3. The empty state is missing, so this is a draft.", true},
		{"reader", "main", "refactor" + scope + "split the reader", "Moves the parsing out, with no change for users.", false},
		{"cleanup", prefix + "reader", "refactor" + scope + "drop the old reader", "Nothing uses it after the split.", false},
	}
	heads := map[string]string{}
	for _, p := range stacked {
		ref, err := c.svcs.Code.CommitFileOnNewBranch(c.ctx, service.FullView(c.r.Repository), p.base, prefix+p.key, "docs/notes/"+p.key+".md", []byte(notePage(p.title)), c.owner.author, p.title)
		if err != nil {
			return fmt.Errorf("branch %s: %w", prefix+p.key, err)
		}
		heads[p.key] = ref.New.String()
		c.report.Commits++
	}
	// These land after the branch above was cut: the first leaves it out of date, the second also conflicts with it.
	for _, late := range []struct{ key, file, title string }{
		{"api", "errors", "feat" + scope + "describe the errors"},
		{"reader", "cleanup", "refactor" + scope + "plan the cleanup"},
	} {
		ref, err := c.svcs.Code.CommitFile(c.ctx, service.FullView(c.r.Repository), prefix+late.key, "docs/notes/"+late.file+".md", []byte(notePage(late.title)), c.owner.author, late.title)
		if err != nil {
			return fmt.Errorf("branch %s: %w", prefix+late.key, err)
		}
		heads[late.key] = ref.New.String()
		c.report.Commits++
	}

	for _, p := range stacked {
		pr, err := c.svcs.Pull.Create(c.ctx, r.OwnerName, r.Name, c.owner.ID, p.title, p.body, prefix+p.key, p.base, p.draft, nil)
		if err != nil {
			return err
		}
		c.pulls[p.key] = pr
		c.report.Pulls++
		c.event(c.owner, r, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})
		if err := c.svcs.CommitStatus.Upsert(c.ctx, service.FullView(r.Repository), heads[p.key], &model.CommitStatus{
			State: model.CommitStatusSuccess, Context: "tests", Description: "128 tests passed",
			TargetURL: "https://ci.example/" + r.Name + "/tests", CreatorID: c.owner.ID,
		}); err != nil {
			return err
		}
	}
	err := c.svcs.Stack.Restack(c.ctx, r.Repository, service.CloseActor{UserID: c.owner.ID, Username: c.owner.Username}, c.pulls["cleanup"].Number)
	var refused *service.RestackRefusedError
	if !errors.As(err, &refused) {
		return fmt.Errorf("restack of the conflicting pull request = %v, want a refusal", err)
	}
	return nil
}

// In one repository only: its first private branch closes a repository's unreachable commits to its readers for good.
func (c *showcase) seedPrivateBranch() error {
	r := c.r
	if c.hasPrivateBranch || r.Private || len(r.contributors) < 2 {
		return nil
	}
	c.hasPrivateBranch = true
	invited := c.crew(1)
	if invited.ID == c.owner.ID {
		invited = c.crew(0)
	}
	const branch, title = "security/session-expiry", "fix: end a session when its password changes"
	view, err := c.svcs.RefAccess.View(c.ctx, r.Repository, &c.owner.ID)
	if err != nil {
		return err
	}
	if _, err := c.svcs.Code.CommitFileOnNewBranch(c.ctx, view.CreatingPrivate(0), "main", branch, "docs/notes/session-expiry.md",
		[]byte(notePage("Sessions end with the password")), c.owner.author, title); err != nil {
		return fmt.Errorf("branch %s: %w", branch, err)
	}
	c.report.Commits++
	pr, err := c.svcs.Pull.Create(c.ctx, r.OwnerName, r.Name, c.owner.ID, title, "Private until the release with the fix is out.", branch, "main", false, nil)
	if err != nil {
		return err
	}
	c.report.Pulls++
	if pr.Lists == nil || pr.Lists.Head == nil {
		return fmt.Errorf("pull request #%d of %s is visible to everyone", pr.Number, branch)
	}
	return c.svcs.InviteList.Invite(c.ctx, r.Repository, c.owner.ID, *pr.Lists.Head, invited.Username)
}

// Work nobody has opened a pull request for, which the new pull request page suggests. That page takes the newest
// branch and breaks ties by name, so this runs after the other branches and sorts before them.
func (c *showcase) seedUnopenedBranch() error {
	branch := "chore/" + c.st.area + "-notes"
	title := "docs: collect notes on " + c.st.area
	update, err := c.svcs.Code.CommitFileOnNewBranch(c.ctx, service.FullView(c.r.Repository), "main", branch, "docs/notes/"+c.st.area+".md",
		[]byte(notePage("Notes on "+c.st.area)), c.owner.author, title)
	if err != nil {
		return fmt.Errorf("branch %s: %w", branch, err)
	}
	c.report.Commits++
	c.svcs.Event.RecordPush(c.ctx, c.owner.ID, c.owner.Username, &c.r.ID, c.r.Name, c.r.OwnerName, model.PushSummary{
		Branch: branch, CommitTotal: 1, Commits: []model.CommitSummary{{SHA: update.New.String()[:7], Message: title}},
	})
	return nil
}

func (c *showcase) seedBoard() error {
	r, st, svc := c.r, c.st, c.svcs.Project
	if enabled, err := c.stored(); err != nil || !enabled.AllowProjects {
		return err
	}
	board, err := svc.CreateProject(c.ctx, r.OwnerName, r.Name, c.owner.ID, "Next version",
		"Work on "+st.area+", docs and releases. Reviewed every Monday.")
	if err != nil {
		return err
	}
	c.report.Projects++
	columns := map[string]int64{}
	for _, n := range []string{"Backlog", "To do", "In progress", "In review", "Done"} {
		col, err := svc.CreateColumn(c.ctx, board.ID, c.owner.ID, n)
		if err != nil {
			return err
		}
		columns[n] = col.ID
	}
	issue := func(k string) *int64 { return &c.issues[k].ID }
	pull := func(k string) *int64 { return &c.pulls[k].ID }
	for _, card := range []struct {
		column string
		text   topicText
		due    int
		labels []string
		issue  *int64
		pull   *int64
	}{
		{"Backlog", topicText{st.feature.title, "**Waiting for a design.** " + st.feature.body}, 60, []string{"enhancement", "design"}, issue("feature"), nil},
		{"Backlog", st.choice, 30, []string{"question"}, issue("choice"), nil},
		{"To do", topicText{st.slow.title, st.slow.body + "\n\n- [x] Measured\n- [ ] Improved"}, 9, []string{"performance"}, issue("slow"), nil},
		{"To do", topicText{"Announce the next version and tell early users what they need to change before they upgrade", "A long title on purpose, to check how it wraps."}, 12, []string{"documentation"}, nil, nil},
		{"In progress", topicText{st.bug.title, st.bug.body}, -2, []string{"bug"}, issue("bug"), nil},
		{"In progress", topicText{st.doc.title, "Draft pull request. " + st.doc.body}, 4, []string{"documentation", "good first issue"}, nil, pull("doc")},
		{"In review", topicText{"Fix: " + lowerFirst(st.bug.title), "Two review notes are still open."}, 0, []string{"bug"}, nil, pull("fix")},
		{"Done", st.done, -40, []string{"enhancement"}, issue("done"), nil},
		{"Done", topicText{"First attempt: " + lowerFirst(st.feature.title), "Closed without merging."}, -10, []string{"enhancement"}, nil, pull("attempt")},
	} {
		d := model.CardDetails{Title: card.text.title, Description: card.text.body, DueDate: c.day(card.due), IssueID: card.issue, PullID: card.pull}
		for _, a := range c.sample(r.cardAssignable(), 1+c.rng.IntN(3)) {
			d.AssigneeIDs = append(d.AssigneeIDs, a.ID)
		}
		for _, l := range card.labels {
			d.LabelIDs = append(d.LabelIDs, c.labels[l])
		}
		if _, err := svc.CreateCard(c.ctx, board.ID, columns[card.column], c.owner.ID, d); err != nil {
			return fmt.Errorf("card %q: %w", d.Title, err)
		}
		c.report.Cards++
	}
	return nil
}

// Rereads the repository: the struct from Create predates the feature flags' column defaults.
func (c *showcase) stored() (*model.Repository, error) {
	return c.svcs.Repo.Get(c.ctx, c.r.OwnerName, c.r.Name)
}

func (c *showcase) seedDiscussions() error {
	r, st, svc := c.r, c.st, c.svcs.Discussion
	categories, err := svc.ListCategories(c.ctx)
	if err != nil {
		return err
	}
	ids := map[string]int64{}
	for _, cat := range categories {
		ids[cat.Name] = cat.ID
	}
	type reply struct {
		by     int
		text   string
		parent int // 1-based position of the reply it answers; 0 is a top-level reply
	}
	for _, d := range []struct {
		category string
		by       *person
		text     topicText
		labels   []string
		replies  []reply
		answered bool
		locked   bool
	}{
		{"Q&A", c.crew(1), topicText{"How do I set up " + r.Name + " for a team of ten?", "We have one small server.\n\n1. Are the default settings enough?\n2. Do we need a backup from day one?"},
			[]string{"question", "help wanted"}, []reply{
				{0, "The defaults are enough. Change only this:\n\n```yaml\nworkers: 8\nlog_level: warn\n```\n\nAnd yes, start with a daily backup.", 0},
				{1, "That worked. Thank you!", 1},
				{2, "The [runbook](" + c.path("/wiki/runbook") + ") has a backup checklist too.", 0},
			}, true, false},
		{"Ideas", c.crew(2), topicText{st.feature.title, st.feature.body + fmt.Sprintf("\n\nTracked in #%d.\n\n| Option | Good | Bad |\n| --- | --- | --- |\n| On by default | Nobody misses it | May surprise people |\n| Off by default | Safe | Hard to discover |", c.issues["feature"].Number)},
			[]string{"enhancement", "design"}, []reply{{0, "Off by default, with a note in the release.", 0}, {1, "Same here.", 1}}, false, false},
		{"General", c.crew(0), topicText{st.choice.title, st.choice.body + "\n\nWhat works for you?"},
			[]string{"question"}, []reply{{1, "I would keep it simple for now.", 0}, {2, "Agreed. We can look at this again in three months.", 0}}, false, false},
		{"Announcements", c.owner, topicText{"The next version of " + r.Name + " is almost ready", "**New:** " + st.done.title + ".\n\nSee the [releases](" + c.path("/releases") + "). This thread is locked; please use General for questions."},
			[]string{"documentation"}, []reply{{0, "The release candidate is ready to test.", 0}}, false, true},
	} {
		created, err := svc.Create(c.ctx, r.OwnerName, r.Name, d.by.ID, d.by.Username, ids[d.category], d.text.title, d.text.body)
		if err != nil {
			return fmt.Errorf("discussion %q: %w", d.text.title, err)
		}
		c.report.Discussions++
		for _, l := range d.labels {
			if err := c.svcs.Label.AddToDiscussion(c.ctx, r.OwnerName, r.Name, created.Number, c.labels[l]); err != nil {
				return err
			}
		}
		if err := c.react(c.reactors(r, 1+c.rng.IntN(4)), func(uid int64, emoji string) (bool, error) {
			return c.svcs.Reaction.ToggleDiscussion(c.ctx, r.Repository, uid, created.ID, emoji)
		}); err != nil {
			return err
		}
		var posted []int64
		for _, rep := range d.replies {
			var parent *int64
			if rep.parent > 0 {
				parent = &posted[rep.parent-1]
			}
			p := c.crew(rep.by)
			made, err := svc.CreateReply(c.ctx, *created, p.ID, p.Username, rep.text, parent)
			if err != nil {
				return err
			}
			posted = append(posted, made.ID)
			if err := c.react(c.reactors(r, c.rng.IntN(3)), func(uid int64, emoji string) (bool, error) {
				return c.svcs.Reaction.ToggleReply(c.ctx, r.Repository, uid, made.ID, emoji)
			}); err != nil {
				return err
			}
		}
		if d.answered {
			if err := svc.SetAnswer(c.ctx, created.ID, &posted[0]); err != nil {
				return err
			}
		}
		if d.locked {
			if err := svc.Lock(c.ctx, created.ID, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *showcase) seedWiki() error {
	r, st := c.r, c.st
	links := fmt.Sprintf("- [Getting started](%s): install and run it\n- [Architecture](%s): how the parts fit together\n- [Runbook](%s): releases and incidents\n- [Questions and answers](%s)\n",
		c.path("/wiki/getting-started"), c.path("/wiki/architecture"), c.path("/wiki/runbook"), c.path("/wiki/faq"))
	order := []string{"Home", "getting-started", "architecture", "runbook", "faq"}
	for _, p := range []struct {
		slug, content, message string
		by                     *person
	}{
		{"Home", "# " + r.Name + "\n\n" + r.Description + "\n\n## Start here\n\n" + links, "Create the home page", c.owner},
		{"getting-started", "# Getting started\n\n1. Clone the repository\n2. Copy the example settings\n3. Start it\n\n```sh\ngit clone <repository URL>\ncd " + r.Name + "\ncp config.example.yml config.yml\n```\n\n| Setting | Default | Meaning |\n| --- | --- | --- |\n| `port` | 8080 | Where it listens |\n| `log_level` | info | How much it writes |\n| `workers` | 4 | Jobs at the same time |\n", "Add setup steps", c.owner},
		{"architecture", "# Architecture\n\nThe code has three parts:\n\n1. **Input** checks what comes in\n2. **Core** does the work for " + st.area + "\n3. **Output** stores and shows the result\n\n> The core never talks to the network. This keeps the tests fast.\n\n## Open decision\n\n" + st.choice.title + " " + st.choice.body + "\n", "Describe the main parts", c.crew(1)},
		{"runbook", "# Runbook\n\n## Before a release\n\n- [x] All checks pass\n- [x] Release notes written\n- [ ] Backup tested this month\n\n## When something breaks\n\n1. Read the last 100 log lines\n2. Compare with the latest release\n3. Roll back if " + st.area + " is affected\n", "Add release and incident steps", c.crew(2)},
		{"faq", "# Questions and answers\n\n### " + st.choice.title + "\n\n" + st.choice.body + " Still being discussed.\n\n### Where do I report a bug?\n\nOpen an [issue](" + c.path("/issues") + ") and include the version.\n", "Collect common questions", c.crew(1)},
		// A second revision, so the history page has something to compare.
		{"Home", "# " + r.Name + "\n\n" + r.Description + "\n\n**Maintainers:** @" + c.owner.Username + ", @" + c.crew(1).Username + "\n\n## Start here\n\n" + links, "Name the maintainers", c.crew(1)},
	} {
		if err := c.svcs.Code.WikiPageSave(c.ctx, r.OwnerName, r.Name, p.slug, p.content, p.by.author, p.message); err != nil {
			return fmt.Errorf("wiki page %s: %w", p.slug, err)
		}
	}
	c.report.WikiPages += len(order)
	return c.svcs.Code.WikiPageSetOrder(c.ctx, r.OwnerName, r.Name, order, c.owner.author)
}

func (s *seeder) attachAssets(r *seedRepo, rel *model.Release) error {
	for _, a := range []struct{ name, content string }{
		{r.Name + "-" + rel.TagName + "-linux-amd64.txt", strings.Repeat("Demo build of "+r.Name+" "+rel.TagName+"\n", 400)},
		{"checksums.txt", "demo checksum file\n"},
	} {
		_, err := s.svcs.ReleaseAsset.Upload(s.ctx, r.ID, rel.ID, r.owners[0].ID, a.name, strings.NewReader(a.content))
		if errors.Is(err, service.ErrStorageUnconfigured) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("asset %s: %w", a.name, err)
		}
	}
	return nil
}
