package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestDeploymentGate_WarnsWhenSourcesAreUnknown(t *testing.T) {
	for _, unknown := range []bool{true, false} {
		var b strings.Builder
		d := view.ActionsRunData{SourcesUnknown: unknown}
		if err := deploymentReviewDialog(d, view.DeploymentGateView{Environment: "production", NeedsReview: true, MayApprove: true}).Render(t.Context(), &b); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), "could not be read"); got != unknown {
			t.Errorf("unknown %v: warned %v", unknown, got)
		}
	}
}
