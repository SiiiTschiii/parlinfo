package voteposting

import (
	"errors"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// summarySource answers Summary by business number.
type summarySource struct {
	processSource
	answers map[string]*votes.Summary
	errs    map[string]error
}

func (s summarySource) Summary(group []votes.Vote) (*votes.Summary, error) {
	n := group[0].Affair.Number
	return s.answers[n], s.errs[n]
}

// Every vote of a group the source answers for carries the summary; no
// answer and an error both leave the group as it was, and neither stops the
// run.
func TestAttachSummaries(t *testing.T) {
	group := func(n string, size int) []votes.Vote {
		g := make([]votes.Vote, size)
		for i := range g {
			g[i].Affair.Number = n
		}
		return g
	}
	src := summarySource{
		answers: map[string]*votes.Summary{"ok": {Kind: votes.SummaryMotion, Asked: "Der Bundesrat wird beauftragt.", Site: "parlament.ch"}},
		errs:    map[string]error{"down": errors.New("service unavailable")},
	}
	groups := [][]votes.Vote{group("ok", 2), group("none", 1), group("down", 1)}
	attachSummaries(src, groups)

	for _, v := range groups[0] {
		if v.Affair.Summary == nil {
			t.Error("a vote of the answered group has no summary")
		}
	}
	for _, g := range groups[1:] {
		if g[0].Affair.Summary != nil {
			t.Errorf("group %s got a summary", g[0].Affair.Number)
		}
	}
	if votes.GroupSummary(groups[0]) == nil {
		t.Error("the answered group does not report its summary")
	}
}
