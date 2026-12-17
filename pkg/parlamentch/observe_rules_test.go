package parlamentch

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// ruleSource is a source whose cards are scripted per business: no card, no
// card for the group but one per bill, or a failure to reach the service.
type ruleSource struct {
	vs      []votes.Vote
	group   map[string]error // Process's answer per business
	bills   map[string]error // BillProcesses's
	perBill []string         // businesses drawn per bill
}

func (s *ruleSource) FetchRecent(int) ([]votes.Vote, error) { return s.vs, nil }
func (s *ruleSource) GroupByAffair(vs []votes.Vote) ([][]votes.Vote, error) {
	return votes.GroupByAffairAndDate(vs), nil
}
func (s *ruleSource) Jurisdiction() votes.Jurisdiction { return votes.Jurisdiction{Key: "nationalrat"} }
func (s *ruleSource) Process(g []votes.Vote) (*votes.Process, error) {
	return nil, s.group[g[0].Affair.Number]
}
func (s *ruleSource) BillProcesses(g []votes.Vote) ([]*votes.Process, error) {
	s.perBill = append(s.perBill, g[0].Affair.Number)
	return nil, s.bills[g[0].Affair.Number]
}

// The probe draws each card as the bot posts it, each bill's where the group
// has none, and reports a card it could not draw once it has drawn the rest.
func TestLogRecentRules(t *testing.T) {
	now := swiss(2026, 12, 13, 10, 0)
	latency.Now = func() time.Time { return now }
	t.Cleanup(func() { latency.Now = time.Now })
	vote := func(n string, at time.Time) votes.Vote {
		return votes.Vote{SourceID: n, Date: at, Affair: votes.Affair{ID: "1", Number: n}}
	}
	unreachable := errors.New("service down")
	src := &ruleSource{
		vs: []votes.Vote{
			vote("26.041", swiss(2026, 12, 3, 16, 0)),
			vote("26.040", swiss(2026, 12, 10, 9, 0)),
			vote("26.070", swiss(2026, 12, 11, 9, 0)),
			vote("26.001", swiss(2026, 12, 11, 10, 0)),
			vote("23.3828", swiss(2026, 12, 11, 11, 0)), // logged, not a failure
			vote("25.999", swiss(2026, 11, 1, 10, 0)),   // outside the window
		},
		group: map[string]error{"26.040": votes.NoProcess{Reason: "several bills"}, "26.070": unreachable, "26.001": votes.NoProcess{Reason: "no rule"}, "23.3828": votes.ProcessConflict{Rule: "a", Recorded: "b"}},
		bills: map[string]error{"26.001": votes.NoProcess{Reason: "no rule"}},
	}
	err := LogRecentRules(src, 100, 3*24*time.Hour)
	if !errors.Is(err, unreachable) || !strings.Contains(err.Error(), "26.070") || strings.Contains(err.Error(), "23.3828") {
		t.Errorf("err = %v, want the unreachable card's", err)
	}
	if got := strings.Join(src.perBill, " "); got != "26.040 26.001" {
		t.Errorf("drawn per bill: %q, want the groups without a card of their own", got)
	}
}
