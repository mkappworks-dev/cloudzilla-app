package components

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestOrdinal(t *testing.T) {
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 102: "102nd", 111: "111th"} {
		if got := Ordinal(n); got != want {
			t.Errorf("Ordinal(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestMergeabilityBox_Queue(t *testing.T) {
	spot := func(place int, state model.MergeQueueState, passed, failed int) *QueueSpot {
		s := &QueueSpot{RepoPath: "/o/r", Branch: "main", Place: place, State: state, Ahead: place * 10, AtOnce: 3, Strategy: "squash", AddedBy: "ada"}
		if state != model.MergeQueueWaiting {
			s.Commit, s.Checks = "4f0c2abffff", CheckTally{Total: 6, Passed: passed, Failed: failed}
		}
		return s
	}
	own := spot(1, model.MergeQueueTesting, 6, 0)
	own.OwnCommit, own.Ahead = "9c8e2a4ffff", 0
	for _, tt := range []struct {
		name      string
		box       MergeabilityBoxData
		want, not []string
	}{
		{"ready", MergeabilityBoxData{Mergeable: true, Queue: &MergeQueueBox{Waiting: 2}},
			[]string{"Ready for the merge queue", "2 ahead", `hx-post="/p/queue"`, `hx-on::response:error="if(ctx.response.status===409)`}, []string{"begin(true)", "hx-patch", "runs code from a fork"}},
		{"ready for who can skip", MergeabilityBoxData{Mergeable: true, Queue: &MergeQueueBox{CanSkip: true, ForkCommits: []string{"9c8e2a4ffff", "3be07a9ffff"}}},
			[]string{"begin(true)", `hx-patch="/p"`, ">9c8e2a4<", ">3be07a9<", "approves_runs: &#34;9c8e2a4ffff,3be07a9ffff&#34;", " is empty"}, []string{"9c8e2a4f</"}},
		{"auto-merge that publishes", MergeabilityBoxData{RequiredChecks: 1, Publish: &MergePublish{}},
			[]string{`auto_merge: &#39;enable&#39;`, `hx-on::response:error="if(ctx.response.status===409)`}, nil},
		{"waiting", MergeabilityBoxData{Queue: &MergeQueueBox{Spot: spot(5, model.MergeQueueWaiting, 0, 0)}},
			[]string{"5th in the merge queue", "Not tested yet", `hx-delete="/p/queue"`}, []string{"this one is next", "required checks", `hx-post="/p/queue"`}},
		{"failed with one ahead", MergeabilityBoxData{Queue: &MergeQueueBox{Spot: spot(2, model.MergeQueueTesting, 2, 1)}},
			[]string{"2nd in the merge queue, a check failed", "1 of 6 required checks failed", "If #20 leaves the queue"}, nil},
		{"failed with more ahead", MergeabilityBoxData{Queue: &MergeQueueBox{Spot: spot(3, model.MergeQueueTesting, 2, 1)}},
			[]string{"Waiting for the 2 ahead of it"}, []string{"#30"}},
		{"tested by its own commit", MergeabilityBoxData{Queue: &MergeQueueBox{Spot: own}},
			[]string{"Holds the same files as its own commit", "9c8e2a4", "4f0c2ab"}, []string{"that commit"}},
		{"with a member out of sight", MergeabilityBoxData{Queue: &MergeQueueBox{Spot: &QueueSpot{}}},
			[]string{"In the merge queue", "It merges once its checks pass there."}, []string{"Not tested", "added by", "0th"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.box.PatchURL, tt.box.BaseBranch, tt.box.CanWrite, tt.box.CanSquash = "/p", "main", true, true
			var buf bytes.Buffer
			if err := MergeabilityBox(tt.box).Render(t.Context(), &buf); err != nil {
				t.Fatal(err)
			}
			for _, s := range tt.want {
				if !strings.Contains(buf.String(), s) {
					t.Errorf("no %q", s)
				}
			}
			for _, s := range tt.not {
				if strings.Contains(buf.String(), s) {
					t.Errorf("shows %q", s)
				}
			}
			if t.Failed() {
				t.Log(buf.String())
			}
		})
	}
}
