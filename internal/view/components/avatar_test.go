package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func renderString(t *testing.T, ctx context.Context, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if err := c.Render(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

const testKey = "avatars/user/7/" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.png"

func TestAvatar_UsesKeyFromContext(t *testing.T) {
	ctx := WithAvatarKeys(context.Background(), map[string]string{"alice": testKey})
	out := renderString(t, ctx, Avatar("alice", AvatarSizeSM, "alice"))
	for _, want := range []string{`<img`, `data-avatar`, `src="/` + testKey + `"`, `aria-label="alice"`, `width="24"`, `loading="lazy"`, ">A</span>"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %s", want, out)
		}
	}
	if out := renderString(t, ctx, Avatar("bob", AvatarSizeSM, "bob")); strings.Contains(out, "<img") {
		t.Errorf("a name without a key rendered an image: %s", out)
	}
}

// A git author name can equal an unrelated username, so Initials must never
// pick up that user's avatar.
func TestInitials_IgnoresAvatarKeys(t *testing.T) {
	ctx := WithAvatarKeys(context.Background(), map[string]string{"alice": testKey})
	out := renderString(t, ctx, Initials("alice", AvatarSizeSM, "alice"))
	if strings.Contains(out, "<img") || !strings.Contains(out, `aria-label="alice"`) {
		t.Errorf("got %s", out)
	}
}

func TestWithAvatarKeys_MergesWithEarlierKeys(t *testing.T) {
	ctx := WithAvatarKeys(context.Background(), map[string]string{"alice": testKey})
	ctx = WithAvatarKeys(ctx, map[string]string{"acme": "avatars/org/1/x.png"})
	if avatarKeyFor(ctx, "alice") != testKey || avatarKeyFor(ctx, "acme") == "" {
		t.Error("a later WithAvatarKeys dropped earlier keys")
	}
}

func TestInitials_Rule(t *testing.T) {
	for name, want := range map[string]string{
		"siteadmin":      "S",
		"ada-silva":      "A",
		"Malith Kuruppu": "MK",
		"émile zola":     "ÉZ",
		"  ":             "?",
	} {
		if got := initials(name); got != want {
			t.Errorf("initials(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestAvatarStack_OneNameOrAListThatOpens(t *testing.T) {
	stack := func(showNoun bool, names ...string) string {
		return renderString(t, context.Background(), AvatarStack(names, "Reviewer", "Reviewers", showNoun))
	}
	four := stack(true, "alice", "bob", "carol", "dave")
	for _, want := range []string{"<details", ">+2<", `aria-label="Reviewers: alice, bob, carol, dave"`, "<span>Reviewers</span>"} {
		if !strings.Contains(four, want) {
			t.Errorf("want %q in %s", want, four)
		}
	}
	// Two people who share an initial are told apart in the opened list.
	two := stack(false, "ada", "alan")
	for _, name := range []string{"ada", "alan"} {
		if !strings.Contains(two, `<span class="truncate">`+name+"</span>") || !strings.Contains(two, `href="/`+name+`"`) {
			t.Errorf("the list should name and link %s: %s", name, two)
		}
	}
	if strings.Contains(two, ">+") || strings.Contains(two, "<span>Reviewers</span>") {
		t.Errorf("two people need no chip, and the word is off: %s", two)
	}
	one := stack(true, "alice")
	if strings.Contains(one, "<details") || !strings.Contains(one, ">Reviewer</span>") || !strings.Contains(one, `<span class="truncate">alice</span>`) {
		t.Errorf("one person shows the role and the handle, with nothing to open: %s", one)
	}
	if out := stack(true); out != "" {
		t.Errorf("empty stack should render nothing: %s", out)
	}
}

func TestPRListRow_ReviewersAreNotInsideTheRowsLink(t *testing.T) {
	out := renderString(t, context.Background(), PRListRow(PRListRowData{
		OwnerName: "o", RepoName: "r", Number: 1, Title: "t", State: "open", Reviewers: []string{"ada", "alan"},
	}))
	link := out[strings.Index(out, "<a "):]
	link = link[:strings.Index(link, "</a>")]
	if !strings.Contains(link, `href="/o/r/pulls/1"`) || strings.Contains(link, "<details") {
		t.Errorf("the row's link must not wrap the control that lists the reviewers: %s", out)
	}
}

func TestAvatarStack_GhostIsListedOnceWithoutALink(t *testing.T) {
	out := renderString(t, context.Background(), AvatarStack([]string{"ghost", "ada", "ghost"}, "Reviewer", "Reviewers", true))
	if !strings.Contains(out, `aria-label="Reviewers: ghost, ada"`) || strings.Contains(out, `href="/ghost"`) {
		t.Errorf("deleted reviewers share the ghost, which has no profile: %s", out)
	}
}
