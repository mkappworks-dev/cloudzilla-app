package handler

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestDiscussionWriteStatus(t *testing.T) {
	for _, tt := range []struct {
		err      error
		want     int
		wantText string
	}{
		{service.ErrInvalidReplyParent, http.StatusBadRequest, service.ErrInvalidReplyParent.Error()},
		{fmt.Errorf("wrapped: %w", service.ErrNestedAnswer), http.StatusBadRequest, "wrapped: " + service.ErrNestedAnswer.Error()},
		{service.ErrReplyBodyRequired, http.StatusBadRequest, service.ErrReplyBodyRequired.Error()},
		{service.ErrAnswerNotInDiscussion, http.StatusBadRequest, service.ErrAnswerNotInDiscussion.Error()},
		{errors.New("pq: connection refused at 10.0.0.3"), http.StatusInternalServerError, "internal server error"},
	} {
		code, msg := discussionWriteStatus(tt.err)
		if code != tt.want || msg != tt.wantText {
			t.Errorf("discussionWriteStatus(%v) = %d %q, want %d %q", tt.err, code, msg, tt.want, tt.wantText)
		}
	}
}
