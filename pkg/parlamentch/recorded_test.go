package parlamentch

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

func status(id int, name string, at time.Time) businessStatusDTO {
	// The service writes the Zürich wall clock as though it were UTC.
	wall := time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), 0, time.UTC)
	return businessStatusDTO{BusinessStatusID: id, BusinessStatusName: name, BusinessStatusDate: fmt.Sprintf("/Date(%d)/", wall.UnixMilli())}
}

// The status that counts is the first from the vote's day on that names a
// next step: one stamped before the vote (26.059) or on a later day, as when
// the card is drawn the day after; not bookkeeping, not the voting council's
// own "geplant", and not one after the bill's next decision.
func TestFirstAfter(t *testing.T) {
	vote := swiss(2026, 9, 24, 10, 10)
	ss := []businessStatusDTO{
		status(206, "In Kommission des Ständerats", swiss(2026, 8, 3, 13, 0)),
		status(207, "In Ständerat geplant", swiss(2026, 9, 24, 8, 0)),
		status(208, "In Kommission des Nationalrats", swiss(2026, 9, 24, 8, 48)),
		status(204, "Zugewiesen an die behandelnde Kommission", swiss(2026, 9, 24, 17, 0)),
		status(205, "In Nationalrat geplant", swiss(2026, 11, 20, 9, 0)),
	}
	for _, tt := range []struct {
		name  string
		ss    []businessStatusDTO
		until string
		want  int
	}{
		{"stamped before the vote", ss, "", 208},
		{"recorded the day after", append(ss[:2:2], status(208, "In Kommission des Nationalrats", swiss(2026, 9, 25, 9, 0)), ss[4]), "", 208},
		{"entered late in the evening", append(ss[:2:2], status(208, "In Kommission des Nationalrats", swiss(2026, 9, 24, 23, 30))), "2026-09-25", 208},
		{"only after the next decision", append(ss[:2:2], ss[4]), "2026-11-19", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := firstAfter(tt.ss, councilStates, vote, tt.until)
			if got := map[bool]int{true: s.BusinessStatusID}[ok]; got != tt.want {
				t.Errorf("firstAfter = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestApplyRecorded(t *testing.T) {
	w, pw := pathWordsByLanguage[votes.German], processWordsByLanguage[votes.German]
	filed := votes.ProcessStep{Label: "Ständerat", Detail: "26.06.2026 · eingereicht", State: votes.StepDone}
	adopted := votes.ProcessStep{Label: "Ständerat", Detail: "Erstrat · 24.09.2026 · angenommen", State: votes.StepCurrent, Verdict: votes.VerdictAdopted}
	toNR := &votes.Process{Next: "Vorberatung in der Kommission des Nationalrats (RK-N)", Steps: []votes.ProcessStep{filed, adopted,
		{Label: "Kommission des Nationalrats", Detail: "RK-N", State: votes.StepNext},
		{Label: "Nationalrat", Detail: "Zweitrat", State: votes.StepNext}}}
	rejected := adopted
	rejected.Detail, rejected.State, rejected.Verdict = "Erstrat · 24.09.2026 · abgelehnt", votes.StepEnded, votes.VerdictNone
	closed := &votes.Process{StatusLabel: pw.statusHeading, Next: "Erledigt", Steps: []votes.ProcessStep{filed, rejected}}
	alone := &votes.Process{Steps: []votes.ProcessStep{filed, adopted}}
	at := swiss(2026, 9, 24, 16, 0)

	for _, tt := range []struct {
		name   string
		p      *votes.Process
		s      businessStatusDTO
		same   bool
		steps  string
		next   string
		status string
	}{
		{name: "agrees: the rule's steps stay", p: toNR, s: status(208, "In Kommission des Nationalrats", at), same: true},
		{name: "a rejection the service records closed", p: closed, s: status(229, "Erledigt", at), same: true},
		{name: "Erledigt where the rule goes on", p: toNR, s: status(229, "Erledigt", at),
			steps:  "Ständerat | 26.06.2026 · eingereicht | 00\nStänderat | Erstrat · 24.09.2026 · angenommen | 41\n",
			next:   "Erledigt",
			status: pw.statusHeading},
		{name: "a council where the rule has the committee", p: toNR, s: status(205, "In Nationalrat geplant", at),
			steps: "Ständerat | 26.06.2026 · eingereicht | 00\nStänderat | Erstrat · 24.09.2026 · angenommen | 11\nIn Nationalrat geplant |  | 30\n",
			next:  "In Nationalrat geplant"},
		{name: "a status where the rule has none", p: alone, s: status(208, "In Kommission des Nationalrats", at),
			steps: "Ständerat | 26.06.2026 · eingereicht | 00\nStänderat | Erstrat · 24.09.2026 · angenommen | 11\nIn Kommission des Nationalrats |  | 30\n",
			next:  "In Kommission des Nationalrats"},
		{name: "a closed card goes on", p: closed, s: status(206, "In Kommission des Ständerats", at),
			steps: "Ständerat | 26.06.2026 · eingereicht | 00\nStänderat | Erstrat · 24.09.2026 · abgelehnt | 12\nIn Kommission des Ständerats |  | 30\n",
			next:  "In Kommission des Ständerats"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := applyRecorded(w, pw, tt.p, tt.s)
			if tt.same {
				if got != tt.p {
					t.Errorf("card changed:\n%s", stepLines(got.Steps))
				}
				return
			}
			if err := got.Validate(); err != nil {
				t.Errorf("invalid: %v", err)
			}
			if stepLines(got.Steps) != tt.steps || got.Next != tt.next || got.StatusLabel != tt.status {
				t.Errorf("got\n%s%q %q\nwant\n%s%q %q", stepLines(got.Steps), got.StatusLabel, got.Next, tt.steps, tt.status, tt.next)
			}
		})
	}
}

// The service had 23.3828, adopted by both councils, "In Kommission des
// Nationalrats" from 11:32 to 12:53 on the day of the vote (the
// answer was recorded after the correction, and that status put back by hand). The rule says it goes to the Bundesrat, so the
// vote is held rather than posted with either.
func TestWithRecorded_Conflict(t *testing.T) {
	c := newPathClient(t, "wrong_status")
	at := swiss(2026, 12, 17, 9, 49)
	v := votes.Vote{SourceID: "x", Date: at, Affair: votes.Affair{ID: "20233828", Type: typeMotion}}
	p, err := c.filedPath(20233828, filedVote{council: councilStates, kind: typeMotion, adopted: true, v: v})
	var conflict votes.ProcessConflict
	if p != nil || !errors.As(err, &conflict) {
		t.Fatalf("filedPath = %+v, %v, want a conflict", p, err)
	}
	if want := (votes.ProcessConflict{Rule: "Überwiesen an den Bundesrat", Recorded: "In Kommission des Nationalrats"}); conflict != want {
		t.Errorf("conflict = %+v, want %+v", conflict, want)
	}

	cur := votes.ProcessStep{Label: "Ständerat", State: votes.StepCurrent, Verdict: votes.VerdictAdopted}
	finals := votes.ProcessStep{Label: c.pathWords().finalsBoth, State: votes.StepNext}
	for name, p := range map[string]*votes.Process{
		"no rule":                        {Steps: []votes.ProcessStep{cur}},
		"Schlussabstimmung some time on": {Steps: []votes.ProcessStep{cur, finals}, StatusLabel: c.processWords().pendingHeading, Next: c.processWords().pendingFinal},
	} {
		got, err := c.withRecorded(20233828, 0, councilStates, at, false, p)
		if err != nil || got.Next != "In Kommission des Nationalrats" {
			t.Errorf("%s: %+v, %v, want the recorded status", name, got, err)
		}
	}
}

// The service recorded the Nationalrat's refusal of 25.500 as the Ständerat's:
// the card shows it once, as this vote.
func TestInitiativePath_MisfiledCouncil(t *testing.T) {
	c := newPathClient(t, "misfiled_council")
	v := votes.Vote{SourceID: "x", Date: swiss(2026, 12, 17, 10, 19), Affair: votes.Affair{ID: "20250500", Type: typeParlIv}}
	p, err := c.initiativePath(20250500, initiativeVote{council: councilNational, kind: typeParlIv, v: v})
	if err != nil {
		t.Fatal(err)
	}
	want := "Nationalrat | 19.12.2025 · eingereicht | 00\nNationalrat | 17.12.2026 · keine Folge gegeben | 20\n"
	if got := stepLines(p.Steps); got != want {
		t.Errorf("steps =\n%s\nwant\n%s", got, want)
	}
}

// The card does not always draw the rule's next step, and a step missing from
// it must neither hold a vote the service agrees on nor let a contradiction by.
func TestRuleNext_StepNotDrawn(t *testing.T) {
	w, pw := pathWordsByLanguage[votes.German], processWordsByLanguage[votes.German]
	cur := votes.ProcessStep{Label: "Nationalrat", State: votes.StepCurrent, Verdict: votes.VerdictAdopted}
	for name, tc := range map[string]struct {
		p    votes.Process
		want expectation
	}{
		"committee left out of a long card": {
			votes.Process{Steps: []votes.ProcessStep{cur, {Label: w.councils[councilStates], State: votes.StepNext}}, Next: withAbbr(w.nextCommittee[councilStates], "WAK-S")},
			expectation{nextCommittee, councilStates},
		},
		"Schlussabstimmung named by the line alone": {
			votes.Process{Steps: []votes.ProcessStep{cur}, StatusLabel: pw.pendingHeading, Next: pw.pendingFinal},
			expectation{kind: nextFinals},
		},
	} {
		if got := ruleNext(w, pw, &tc.p); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
