package service

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func TestActionPackLimits_BoundWhatIsStored(t *testing.T) {
	s := &ActionSourceService{cfg: config.CIConfig{MaxActionBytes: 1000}}
	done, err := s.packLimits().Reserve(context.Background(), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	done()
	_, err = s.packLimits().Reserve(context.Background(), 10_001)
	if err == nil {
		t.Fatal("more than ten times the limit was accepted")
	}
	if got := s.fetchError(workflow.Origin{}, &importGuard{}, err, false); !strings.Contains(got.Error(), "unpacks to more than this server accepts") {
		t.Errorf("message = %q", got)
	}
}
