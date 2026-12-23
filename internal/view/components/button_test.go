package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestButtonVariants_Look(t *testing.T) {
	looks := map[ButtonVariant]string{
		ButtonDefault:            "bg-primary text-primary-foreground hover:bg-primary/90",
		ButtonOutline:            "border border-input bg-card hover:bg-accent",
		ButtonGhost:              "text-muted-foreground hover:bg-accent hover:text-foreground",
		ButtonDestructiveOutline: "border border-destructive/40 bg-card text-destructive hover:bg-destructive/10 hover:border-destructive",
		ButtonDestructive:        "bg-destructive-fill text-destructive-fill-foreground hover:bg-destructive-fill/90",
		ButtonDestructiveGhost:   "text-muted-foreground hover:text-destructive hover:bg-destructive/10",
		ButtonSuccess:            "bg-success-fill text-success-fill-foreground hover:bg-success-fill/90",
		ButtonLink:               "text-foreground underline-offset-4 hover:underline",
	}
	for variant, look := range looks {
		var buf bytes.Buffer
		if err := Button(variant, ButtonSizeDefault, nil).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), look) {
			t.Errorf("%s: %s does not carry %q", variant, buf.String(), look)
		}
	}
}
