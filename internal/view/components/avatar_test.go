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

func TestAvatarStack_TwoAvatarsThenOverflowChip(t *testing.T) {
	out := renderString(t, context.Background(), AvatarStack([]string{"alice", "bob", "carol", "dave"}, "reviewer", "reviewers"))
	if got := strings.Count(out, "h-6 w-6"); got != 2 {
		t.Errorf("want 2 avatars at 24px, got %d in %s", got, out)
	}
	for _, want := range []string{">+2<", `title="carol, dave"`, `aria-label="4 reviewers: alice, bob, carol, dave"`} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %s", want, out)
		}
	}
	if out := renderString(t, context.Background(), AvatarStack([]string{"alice", "bob"}, "reviewer", "reviewers")); strings.Contains(out, ">+") {
		t.Errorf("two people need no chip: %s", out)
	}
	if out := renderString(t, context.Background(), AvatarStack(nil, "reviewer", "reviewers")); out != "" {
		t.Errorf("empty stack should render nothing: %s", out)
	}
}
