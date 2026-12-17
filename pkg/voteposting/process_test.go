package voteposting

import (
	"errors"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votelog"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// processSource is a votes.Source that also says where a business stands, with
// a fixed answer per business number.
type processSource struct {
	votes.Source
	answers map[string]*votes.Process
	errs    map[string]error
}

func (s processSource) Process(group []votes.Vote) (*votes.Process, error) {
	n := group[0].Affair.Number
	return s.answers[n], s.errs[n]
}

func validProcess() *votes.Process {
	return &votes.Process{
		Steps: []votes.ProcessStep{
			{Label: "Nationalrat", Detail: "Annahme", State: votes.StepCurrent, Verdict: votes.VerdictAdopted},
			{Label: "In Kommission des Ständerats", State: votes.StepNext},
		},
		Next: "In Kommission des Ständerats",
	}
}

// Every group the source answers for carries the process on each vote; every
// other outcome — no answer, an error, an invalid process — leaves the group as
// it was, and none of them stops the run.
func TestAttachProcesses(t *testing.T) {
	group := func(n string, size int) []votes.Vote {
		g := make([]votes.Vote, size)
		for i := range g {
			g[i].Affair.Number = n
		}
		return g
	}
	invalid := validProcess()
	invalid.Next = ""

	src := processSource{
		answers: map[string]*votes.Process{"ok": validProcess(), "invalid": invalid},
		errs: map[string]error{
			"down":    errors.New("service unavailable"),
			"no-rule": votes.NoProcess{Reason: "Geschäftsart Petition: keine Regel"},
		},
	}
	groups := [][]votes.Vote{group("ok", 2), group("none", 1), group("down", 1), group("invalid", 1), group("no-rule", 1)}
	attachProcesses(src, groups)

	for _, v := range groups[0] {
		if v.Affair.Process == nil {
			t.Error("a vote of the answered group has no process")
		}
	}
	for _, g := range groups[1:] {
		if g[0].Affair.Process != nil {
			t.Errorf("group %s got a process: %+v", g[0].Affair.Number, g[0].Affair.Process)
		}
	}
}

// billSource is a processSource that also says where each vote's bill stands.
type billSource struct {
	processSource
	bills map[string][]*votes.Process
}

func (s billSource) BillProcesses(group []votes.Vote) ([]*votes.Process, error) {
	ps, ok := s.bills[group[0].Affair.Number]
	if !ok {
		return nil, votes.NoProcess{Reason: "keine Regel"}
	}
	return ps, nil
}

// A group with no process it shares gets one per bill where the source has
// them: each vote its own, a vote without one none. A process the group shares
// is never split, and a source's answer that does not match the votes one to
// one is dropped whole rather than pinned to the wrong votes.
func TestAttachProcesses_PerBill(t *testing.T) {
	group := func(n string, size int) []votes.Vote {
		g := make([]votes.Vote, size)
		for i := range g {
			g[i].Affair.Number = n
		}
		return g
	}
	second := validProcess()
	second.Next = "Erledigt"
	second.StatusLabel = "Stand der Beratungen:"
	second.Steps = []votes.ProcessStep{{Label: "Nationalrat", Detail: "Ablehnung", State: votes.StepEnded}}

	src := billSource{
		processSource: processSource{
			answers: map[string]*votes.Process{"shared": validProcess()},
			errs: map[string]error{
				"apart":    votes.NoProcess{Reason: "Entwürfe mit verschiedenem Verlauf"},
				"mismatch": votes.NoProcess{Reason: "Entwürfe mit verschiedenem Verlauf"},
			},
		},
		bills: map[string][]*votes.Process{
			"apart":    {validProcess(), nil, second},
			"mismatch": {validProcess()},
			"shared":   {nil, nil},
		},
	}
	apart, mismatch, shared := group("apart", 3), group("mismatch", 2), group("shared", 2)
	attachProcesses(src, [][]votes.Vote{apart, mismatch, shared})

	if !apart[0].Affair.Process.Equal(validProcess()) || apart[1].Affair.Process != nil || !apart[2].Affair.Process.Equal(second) {
		t.Errorf("apart: got %+v, %+v, %+v", apart[0].Affair.Process, apart[1].Affair.Process, apart[2].Affair.Process)
	}
	if votes.GroupProcess(apart) != nil {
		t.Error("apart: the group reports a process it does not share")
	}
	for _, v := range mismatch {
		if v.Affair.Process != nil {
			t.Errorf("mismatch: a vote got %+v from an answer for fewer votes", v.Affair.Process)
		}
	}
	if votes.GroupProcess(shared) == nil {
		t.Error("shared: the group's own process was replaced")
	}
}

// A vote whose source contradicts our next step is not posted and not logged,
// and fails the run; the vote after it is posted. Where the source merely could
// not be read, the vote is posted without a process, as before.
func TestProcessConflictHoldsTheVote(t *testing.T) {
	defer setupTempDir(t)()
	held := createVote("held", "23.3828", "2026-12-17")
	down := createVote("down", "26.4326", "2026-12-17")
	next := createVote("next", "25.500", "2026-12-17")
	groups := [][]votes.Vote{{held}, {down}, {next}}
	attachProcesses(processSource{
		answers: map[string]*votes.Process{"25.500": validProcess()},
		errs: map[string]error{
			"23.3828": votes.ProcessConflict{Rule: "Überwiesen an den Bundesrat", Recorded: "In Kommission des Nationalrats"},
			"26.4326": errors.New("service unavailable"),
		},
	}, groups)

	voteLog := votelog.NewEmpty(testJurisdiction, votelog.PlatformX)
	posted, err := PostToPlatform(groups, &MockPlatform{maxPosts: 10}, SingleLog(testJurisdiction, voteLog), false)
	if !errors.Is(err, ErrProcessConflict) || !IsRejectedVoteError(err) {
		t.Errorf("err = %v, want ErrProcessConflict as a rejected vote", err)
	}
	if posted != 2 || voteLog.IsPosted("held") || !voteLog.IsPosted("down") || !voteLog.IsPosted("next") {
		t.Errorf("posted %d, held logged %v, down logged %v, next logged %v", posted, voteLog.IsPosted("held"), voteLog.IsPosted("down"), voteLog.IsPosted("next"))
	}
}
