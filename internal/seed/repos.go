package seed

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// The busy repository passes the limits its pages page or cut at: 20 branches and 10 contributors.
const (
	busyWriters  = 11
	busyFeatures = 24
	busyTags     = 12
)

type seedRepo struct {
	*model.Repository
	owners       []*person // the user owner, or the org's owners
	contributors []*person // owners first, then writer collaborators
	readers      []*person // who may read a private repo: contributors plus reader collaborators
	weight       float64   // 0..1 popularity; scales history and activity
	busy         bool
	langs        []*language
	history      historyResult
	labels       []*model.Label
	milestones   []*model.Milestone
	issues       []*model.Issue
	pulls        []*model.PullRequest
}

func (r *seedRepo) canRead(p *person) bool {
	return !r.Private || containsPerson(r.readers, p)
}

func (s *seeder) visitor(r *seedRepo) *person {
	if r.Private {
		return pick(s.rng, r.readers)
	}
	return s.person()
}

func (s *seeder) repoName(owner string, taken map[string]bool) string {
	for {
		name := pick(s.rng, repoAdjectives) + "-" + pick(s.rng, repoNouns)
		if !taken[owner+"/"+name] {
			taken[owner+"/"+name] = true
			return name
		}
	}
}

// How many of the last repositories are private and the superadmin's: chance alone can leave the account people sign in
// with first without any.
func adminPrivateRepos(total int) int { return min(2, total/4) }

func (s *seeder) seedRepos() error {
	taken := map[string]bool{}
	for i := range s.opts.Repos {
		adminPrivate := i >= s.opts.Repos-adminPrivateRepos(s.opts.Repos)
		// Chance alone can leave seedFork without a public repository that the superadmin has no part in.
		forkable := i == 1 && !adminPrivate && len(s.people) > 1
		r := &seedRepo{weight: math.Pow(s.rng.Float64(), 3)}
		if i == 0 {
			r.busy, r.weight = true, 1
		}
		r.langs = []*language{pick(s.rng, languages)}
		if chance(s.rng, 0.3) {
			r.langs = append(r.langs, pick(s.rng, languages))
		}
		topic := pick(s.rng, purposeTopics)
		desc := fmt.Sprintf(pick(s.rng, repoPurposes), pick(s.rng, repoNouns), topic)
		private := adminPrivate || !r.busy && !forkable && chance(s.rng, 0.2)

		var pool []*person
		var err error
		if !adminPrivate && !r.busy && !forkable && len(s.orgs) > 0 && chance(s.rng, 0.35) {
			o := pick(s.rng, s.orgs)
			name := s.repoName(o.Name, taken)
			r.Repository, err = s.svcs.Org.CreateRepo(s.ctx, o.ID, o.owners[0].ID, name, desc, private, service.RepoInitOptions{})
			r.owners, pool = o.owners, o.members
		} else {
			p := s.people[0]
			if forkable {
				p = pick(s.rng, s.people[1:])
			} else if !adminPrivate && !r.busy {
				p = s.person()
			}
			name := s.repoName(p.Username, taken)
			r.Repository, err = s.svcs.Repo.Create(s.ctx, p.ID, p.Username, name, desc, private, service.RepoInitOptions{})
			r.owners, pool = []*person{p}, s.people
		}
		if err != nil {
			return err
		}

		r.contributors = append([]*person{}, r.owners...)
		writers := 1 + int(r.weight*6) + s.rng.IntN(2)
		if r.busy {
			writers = busyWriters
		}
		notWriters := slices.Clone(r.owners)
		if forkable {
			notWriters = append(notWriters, s.people[0])
		}
		for _, p := range s.sample(pool, writers, notWriters...) {
			if err := s.svcs.Repo.AddCollaborator(s.ctx, r.Repository, r.owners[0].ID, p.Username, string(model.RoleWriter)); err != nil {
				return fmt.Errorf("collaborator on %s: %w", r.Name, err)
			}
			r.contributors = append(r.contributors, p)
		}
		r.readers = append([]*person{}, r.contributors...)
		if r.Private {
			for _, p := range s.sample(s.people, s.rng.IntN(4), r.contributors...) {
				if err := s.svcs.Repo.AddCollaborator(s.ctx, r.Repository, r.owners[0].ID, p.Username, string(model.RoleReader)); err != nil {
					return fmt.Errorf("reader on %s: %w", r.Name, err)
				}
				r.readers = append(r.readers, p)
			}
		}
		for _, p := range r.contributors {
			if err := s.svcs.Watch.Watch(s.ctx, r.OwnerName, r.Name, p.ID, model.WatchLevelWatching); err != nil {
				return err
			}
		}
		topics := []string{strings.ToLower(r.langs[0].Name), topic}
		if chance(s.rng, 0.5) {
			if extra := pick(s.rng, purposeTopics); extra != topic {
				topics = append(topics, extra)
			}
		}
		if err := s.svcs.Topic.SetTopics(s.ctx, r.ID, topics); err != nil {
			return fmt.Errorf("topics on %s: %w", r.Name, err)
		}

		if err := s.writeHistory(r); err != nil {
			return fmt.Errorf("history of %s/%s: %w", r.OwnerName, r.Name, err)
		}
		s.repos = append(s.repos, r)
		s.report.Repos++
	}
	return nil
}

func (s *seeder) writeHistory(r *seedRepo) error {
	authors := make([]service.GitAuthor, len(r.contributors))
	for i, p := range r.contributors {
		authors[i] = p.author
	}
	end := s.opts.Now.Add(-time.Duration(s.rng.IntN(72)) * time.Hour)
	age := time.Duration(60+s.rng.IntN(300)) * 24 * time.Hour
	spec := historySpec{
		Module:      "example.test/" + r.OwnerName + "/" + r.Name,
		Name:        r.Name,
		Description: r.Description,
		Langs:       r.langs,
		Authors:     authors,
		Start:       end.Add(-age),
		End:         end,
		MainCommits: 4 + int(r.weight*36) + s.rng.IntN(5),
		Tags:        1 + int(r.weight*4),
	}
	if containsPerson(r.owners, s.people[0]) {
		spec.Files = map[string]string{ciWorkflowPath: ciWorkflow}
	}
	features := 1 + int(r.weight*6) + s.rng.IntN(2)
	if r.busy {
		features, spec.Tags = busyFeatures, busyTags
	}
	for range features {
		spec.Features = append(spec.Features, featureSpec{
			Author:  s.rng.IntN(len(authors)),
			Commits: 1 + s.rng.IntN(3),
			Merge:   chance(s.rng, 0.55),
		})
	}

	dir, err := service.RepoDir(s.root, r.OwnerName, r.Name+".git")
	if err != nil {
		return err
	}
	if r.history, err = buildHistory(dir, s.rng, spec); err != nil {
		return err
	}
	s.report.Commits += spec.MainCommits
	for _, f := range r.history.Features {
		s.report.Commits += f.Commits
		if f.Merge {
			s.report.Commits++
		}
	}
	return s.postReceive(r, dir)
}

func (s *seeder) postReceive(r *seedRepo, dir string) error {
	gitRepo, err := gogit.PlainOpen(dir)
	if err != nil {
		return err
	}
	cmds := []*packp.Command{{Name: plumbing.NewBranchReferenceName("main"), New: r.history.MainTip}}
	for _, f := range r.history.Features {
		cmds = append(cmds, &packp.Command{Name: plumbing.NewBranchReferenceName(f.Branch), New: f.Tip})
	}
	if err := s.svcs.Repo.OnPostReceive(s.ctx, r.Repository, gitRepo, 0, cmds); err != nil {
		return err
	}
	pusher := r.owners[0]
	for _, ps := range s.svcs.Repo.PushSummaries(gitRepo, cmds) {
		s.svcs.Event.RecordPush(s.ctx, pusher.ID, pusher.Username, &r.ID, r.Name, r.OwnerName, ps)
	}
	if err := s.svcs.Index.IndexRepo(s.ctx, r.Repository); err != nil {
		return err
	}
	return s.svcs.Dependency.ParseAndStore(s.ctx, r.Repository)
}

// Gives the superadmin a fork with a pull request open upstream, so deleting its branch names a pull request in another
// repository. It runs after every step that fills s.repos, which the fork stays out of.
func (s *seeder) seedFork() error {
	admin := s.people[0]
	for _, r := range s.repos {
		if r.Private || containsPerson(r.contributors, admin) {
			continue
		}
		fork, err := s.svcs.Repo.Fork(s.ctx, r.OwnerName, r.Name, admin.ID, admin.Username, service.ForkOptions{})
		if err != nil {
			return fmt.Errorf("fork %s/%s: %w", r.OwnerName, r.Name, err)
		}
		s.report.Repos++
		const branch, title = "docs/upgrade-notes", "docs: explain how to upgrade"
		if _, err := s.svcs.Code.CommitFileOnNewBranch(s.ctx, service.FullView(fork), "main", branch, "docs/upgrade.md",
			[]byte(notePage("Upgrade")), admin.author, title); err != nil {
			return fmt.Errorf("branch %s: %w", branch, err)
		}
		s.report.Commits++
		pr, err := s.svcs.Pull.CreateFromHead(s.ctx, r.OwnerName, r.Name, fork.OwnerName+"/"+fork.Name, admin.ID, title,
			"Written while upgrading our own copy.", branch, "main", false, nil)
		if err != nil {
			return fmt.Errorf("pull request from the fork: %w", err)
		}
		s.report.Pulls++
		s.event(admin, r, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})
		return nil
	}
	return nil
}

// Offers the superadmin two repositories, which wait for an answer.
func (s *seeder) seedTransfers() error {
	admin, offered := s.people[0], 0
	for _, r := range s.repos {
		owner := r.owners[0]
		if offered == 2 {
			break
		}
		if r.Private || owner.ID == admin.ID || owner.Username != r.OwnerName {
			continue
		}
		if _, err := s.svcs.Repo.TransferRepo(s.ctx, r.Repository, owner.ID, admin.Username); err != nil {
			return fmt.Errorf("offer %s/%s: %w", r.OwnerName, r.Name, err)
		}
		offered++
	}
	return nil
}
