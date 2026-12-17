package parlamentch

import (
	"log"
	"strings"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// A card's next step comes from the rules of the Parlamentsgesetz, so that
// it is complete when the vote is posted, minutes after it. The service
// records where the business went, usually some hours later. Where it has by
// the time the card is drawn, that record takes precedence: one that agrees
// with the rule leaves the rule's steps, which name more (the committee's
// abbreviation, the Zweitrat, the Schlussabstimmungen). Where the rule names
// no next step, the record supplies it, and that is logged (event=rule) so
// that a rule can be added. Where the rule names another step, one of the two
// is wrong and the card cannot tell which: on 17.12.2026 the service had
// 23.3828, adopted by both councils, "In Kommission des Nationalrats" for two
// hours before correcting it to "Überwiesen an den Bundesrat". The vote is
// then held (votes.ProcessConflict): not posted, reported as an error, and
// tried again by the next run, until the service or the rule is corrected.
// The latency probe draws the cards of the last days and logs both cases,
// once the statuses are in.
//
// The status that counts is the first that names a next step from the vote's
// day on, the step the vote led to, and before the bill's next decision,
// whose statuses are that decision's. Its stamp is compared by day, not with
// the vote's time: it is the clock time the status was entered at, but often
// on the vote's day although that was the next morning, and so can be before
// the vote it follows (26.059, 08:48 for a vote at 10:10).

// nextKind is what a next step is, the rule's or the service's.
type nextKind int

const (
	nextNone nextKind = iota
	nextDone
	nextCommittee
	nextCouncil
	nextTransmitted
	nextFinals
	nextConference
	nextOther
)

// expectation is a next step's kind, and the council it is in where it names
// one (0: either or both).
type expectation struct {
	kind    nextKind
	council int
}

// statusNext is what the service's BusinessStatusIds say comes next. The
// ones missing are its bookkeeping, not a step: filed, the Federal Council's
// answer, assigned, a committee done, reports, several drafts.
var statusNext = map[int]expectation{
	statusInCommitteeNational: {nextCommittee, councilNational},
	statusInCommitteeStates:   {nextCommittee, councilStates},
	223:                       {nextCommittee, councilNational}, // Vorprüfung - in Kommission des Nationalrates
	225:                       {nextCommittee, councilStates},   // Vorprüfung - in Kommission des Ständerates
	227:                       {nextCommittee, 0},               // In beiden Kommissionen
	205:                       {nextCouncil, councilNational},   // In Nationalrat geplant
	207:                       {nextCouncil, councilStates},     // In Ständerat geplant
	228:                       {nextCouncil, 0},                 // In beiden Räten geplant
	209:                       {nextTransmitted, 0},             // Überwiesen an den Bundesrat
	219:                       {nextFinals, 0},                  // Geplant für die Schlussabstimmung
	221:                       {nextConference, 0},              // In Einigungskonferenz
	statusDone:                {nextDone, 0},
	220:                       {nextOther, 0}, // Zurückgewiesen an den Bundesrat
	232:                       {nextOther, 0}, // In Vereinigter Bundesversammlung geplant
}

// plannedIn is the status that a council is to deliberate the business: on
// the day it votes, the state before the vote, not after it.
var plannedIn = [3]int{0, 205, 207}

// recordedNext is the status the vote led to, if the service has recorded it.
func (c *Client) recordedNext(id, billNumber int64, council int, at time.Time) (businessStatusDTO, bool) {
	ss, err := c.statuses(id)
	if err != nil {
		log.Printf("⚠️  parlamentch: no status history for %d, the card keeps the rule's next step: %v", id, err)
		return businessStatusDTO{}, false
	}
	return firstAfter(ss, council, at, c.nextDecisionDay(id, billNumber, at))
}

// firstAfter is the first of the statuses from at's day on, and before the
// day until where it is given, that says what comes next, leaving out the
// council's own "geplant".
func firstAfter(ss []businessStatusDTO, council int, at time.Time, until string) (businessStatusDTO, bool) {
	day := at.In(zurich).Format("2006-01-02")
	var first businessStatusDTO
	var firstAt time.Time
	for _, s := range ss {
		t := parseODataDate(s.BusinessStatusDate)
		d := t.In(zurich).Format("2006-01-02")
		if _, ok := statusNext[s.BusinessStatusID]; !ok || s.BusinessStatusID == plannedIn[council] || d < day || until != "" && d >= until {
			continue
		}
		if strings.TrimSpace(s.BusinessStatusName) != "" && (firstAt.IsZero() || t.Before(firstAt)) {
			first, firstAt = s, t
		}
	}
	return first, !firstAt.IsZero()
}

// nextDecisionDay is the day of the first decision on the bill after at's
// day, by either council or a committee, or "" where there is none yet or it
// cannot be read.
func (c *Client) nextDecisionDay(id, billNumber int64, at time.Time) string {
	bill, err := c.billOf(id, billNumber)
	if err != nil {
		return ""
	}
	rs, err := c.resolutions(bill)
	if err != nil {
		return ""
	}
	day := at.In(zurich).Format("2006-01-02")
	for _, r := range rs {
		if d := odataDay(r.ResolutionDate); d > day {
			return d
		}
	}
	return ""
}

// ruleNext reads what the rule drew as next from the card: its first step
// to come, or the vote's step closing the business.
func ruleNext(w pathWords, pw processWords, p *votes.Process) expectation {
	cur := -1
	for i, s := range p.Steps {
		if s.State != votes.StepNext {
			cur = i
		}
	}
	if cur < 0 {
		return expectation{}
	}
	if s := p.Steps[cur].State; s == votes.StepEnded || s == votes.StepCompleted {
		return expectation{kind: nextDone}
	}
	if cur == len(p.Steps)-1 {
		if p.StatusLabel == pw.pendingHeading {
			// Several bills adopted at once: the line alone says the
			// Schlussabstimmung is ahead (see withRecordedNext).
			return expectation{kind: nextFinals}
		}
		return expectation{}
	}
	n := p.Steps[cur+1]
	for _, c := range []int{councilNational, councilStates} {
		switch {
		case n.Label == w.committees[c], n.Label == w.diffs && strings.HasPrefix(n.Detail, w.firstIn+" "+w.committees[c]):
			return expectation{nextCommittee, c}
		case n.Label == w.councils[c] && strings.HasPrefix(p.Next, w.nextCommittee[c]):
			// A long card leaves the committee's step out (pathBuilder.fit);
			// its line still names the committee.
			return expectation{nextCommittee, c}
		case n.Label == w.councils[c]:
			return expectation{nextCouncil, c}
		case n.Label == w.finals[c]:
			return expectation{nextFinals, c}
		}
	}
	switch n.Label {
	case pw.transmitted:
		return expectation{kind: nextTransmitted}
	case w.finalsBoth:
		return expectation{kind: nextFinals}
	case w.conference:
		return expectation{kind: nextConference}
	case w.drafting:
		// The committee that drafts; the service records it as in that
		// committee.
		return expectation{kind: nextCommittee}
	}
	return expectation{kind: nextOther}
}

func (e expectation) agrees(r expectation) bool {
	return e.kind == r.kind && (e.council == 0 || r.council == 0 || e.council == r.council)
}

// conflicts reports whether the rule e names a next step and the service's r
// is a different one. A rule that names none contradicts nothing.
func (e expectation) conflicts(r expectation) bool {
	return e.kind != nextNone && !e.agrees(r)
}

// withRecorded compares the rule's next step with the status the service
// recorded since the vote, as the comment at the top says: it fills in a step
// the rule does not name, and returns a votes.ProcessConflict where the two
// name different ones.
// shared is a card drawn for one of several bills, which only Erledigt
// overrides.
func (c *Client) withRecorded(id, billNumber int64, council int, at time.Time, shared bool, p *votes.Process) (*votes.Process, error) {
	if p == nil || c.ruleOnly || at.IsZero() {
		return p, nil
	}
	s, ok := c.recordedNext(id, billNumber, council, at)
	if !ok {
		return p, nil
	}
	if shared && statusNext[s.BusinessStatusID].kind != nextDone {
		// The status is the business's, and with several bills it may be
		// another bill's step: 26.051's MWSTG passed both councils
		// unamended on 01.12.2026, and the NR committee recorded on 10.12
		// was the other bills' Differenzbereinigung. Only Erledigt speaks
		// for every bill.
		return p, nil
	}
	w, pw := c.pathWords(), c.processWords()
	rule := ruleNext(w, pw, p)
	if !rule.agrees(statusNext[s.BusinessStatusID]) {
		latency.Log("rule", "body", c.jurisdiction.Key, "business", id, "council", [3]string{"", "NR", "SR"}[council], "vote", at,
			"rule", rule.String(), "code", s.BusinessStatusID, "name", strings.TrimSpace(s.BusinessStatusName), "at", parseODataDate(s.BusinessStatusDate))
	}
	// "Noch nicht endgültig: Schlussabstimmung beider Räte steht aus" is true
	// whatever the bill goes through first, a committee or the other council,
	// so only a status closing the business contradicts it.
	pending := p.StatusLabel == pw.pendingHeading && statusNext[s.BusinessStatusID].kind != nextDone
	if !pending && rule.conflicts(statusNext[s.BusinessStatusID]) {
		return nil, votes.ProcessConflict{Rule: p.Next, Recorded: strings.TrimSpace(s.BusinessStatusName)}
	}
	return applyRecorded(w, pw, p, s), nil
}

// applyRecorded is withRecorded once the status is known and does not
// contradict the rule.
func applyRecorded(w pathWords, pw processWords, p *votes.Process, s businessStatusDTO) *votes.Process {
	rule, rec := ruleNext(w, pw, p), statusNext[s.BusinessStatusID]
	if rule.agrees(rec) {
		return p
	}
	name := strings.TrimSpace(s.BusinessStatusName)

	cur := -1
	for i, st := range p.Steps {
		if st.State != votes.StepNext {
			cur = i
		}
	}
	if cur < 0 {
		return p
	}
	step := p.Steps[cur]
	hist := p.Steps[:cur]
	out := &votes.Process{VoteAbout: p.VoteAbout}
	if rec.kind == nextDone {
		// Erledigt closes the business on this vote, which needs a verdict
		// to mark the step adopted or rejected; without one the rule's
		// card stands.
		switch step.Verdict {
		case votes.VerdictAdopted:
			step.State = votes.StepCompleted
		case votes.VerdictRejected:
			step.State = votes.StepEnded
		default:
			return p
		}
		out.StatusLabel, out.Next = pw.statusHeading, name
		out.Steps = append(votes.TrimHistory(hist, votes.MaxProcessSteps-1), step)
		return out
	}
	// A vote the rule closed the business with is open again: its step
	// keeps the verdict its state gave it.
	switch step.State {
	case votes.StepEnded:
		step.State, step.Verdict = votes.StepCurrent, votes.VerdictRejected
	case votes.StepCompleted:
		step.State, step.Verdict = votes.StepCurrent, votes.VerdictAdopted
	}
	out.Next = name
	out.Steps = append(append(votes.TrimHistory(hist, votes.MaxProcessSteps-2), step), votes.ProcessStep{Label: name, State: votes.StepNext})
	return out
}

func (e expectation) String() string {
	k := [...]string{"none", "done", "committee", "council", "transmitted", "finals", "conference", "other"}[e.kind]
	if e.council != 0 {
		return k + " " + [3]string{"", "NR", "SR"}[e.council]
	}
	return k
}
