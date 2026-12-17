package parlamentch

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// initiativePath is the status card of a council's vote on whether to give a
// parlamentarische Initiative or a Standesinitiative leave ("Folge geben"),
// in either chamber, in the words of a bill's card (see billPath).
//
// The Vorprüfung runs through both councils' committees and, where a
// committee proposes no leave or the two disagree, both councils
// (Parlamentsgesetz Art. 109, 116). The history is each committee's and each
// council's decision on leave, as the service records them; the steps to come
// follow from the law and the decisions recorded:
//
//   - leave refused to a parlamentarische Initiative: it is done (Art. 109
//     Abs. 3);
//   - leave refused to a Standesinitiative the other council has not decided
//     on: it goes to the other council's committee and the other council, and
//     is done only once both have refused (Art. 116);
//   - leave given where the other council or its committee has not yet given
//     it: the other council's committee, and for a Standesinitiative the
//     other council;
//   - leave given where the other committee refused it: that committee
//     examines it again, and the other council decides;
//   - leave given where the other side has given it too: a committee drafts a
//     bill (Art. 111, 117). For a parlamentarische Initiative it is the
//     committee of the council the initiative was filed in.
//
// Anything else — the other council's refusal of leave this council has now
// given, or its leave this council refuses — goes back and forth by rules
// the card does not guess: the path is shown, the next step is not.
type initiativeVote struct {
	council int
	kind    string // typeParlIv or typeStandesIv
	leave   bool
	v       votes.Vote
	// own marks an initiative filed in the council that votes, which
	// initiativePath reads off the business.
	own bool
}

// leaveDecision is a committee's or a council's decision on leave.
type leaveDecision struct {
	council   int // whose: the council, or the council the committee is of
	committee string
	day       string
	leave     int // 1 leave, -1 no leave, 0 neither: the service's text is shown
	text      string
}

// A committee's decision on leave by its code: 48 "Beschluss, einen
// Erlassentwurf auszuarbeiten", 49 "Keine Zustimmung" ("Nessuna adesione").
const (
	resolutionCommitteeDraft   = 48
	resolutionCommitteeRefuses = 49
)

// Without a code, by its text; the negation is matched first, since
// "Nessuna adesione" also holds the word of approval.
var (
	reNoLeave  = regexp.MustCompile(`(?i)\bkeine\b|\bnicht\b|\bne pas\b|\bpas de\b|\bpas d['’]|\bnon\b|\bnessun[ao]?\b`)
	reYesLeave = regexp.MustCompile(`(?i)folge|zustimmung|suite|adh[ée]sion|seguito|adesione|ausarbeiten|élaborer|elaborare`)
)

func (c *Client) initiativePath(id int64, f initiativeVote) (*votes.Process, error) {
	w, pw := c.pathWords(), c.processWords()
	o := other(f.council)
	day := f.v.DateString()

	var bs []processBusinessDTO
	if err := c.get("/Business", query{
		"$filter": fmt.Sprintf("Language eq '%s' and ID eq %d", c.odataLanguage(), id),
		"$select": "SubmissionCouncil,FederalCouncilProposalText,FederalCouncilProposalDate,SubmissionDate",
	}, &bs); err != nil {
		return nil, err
	}
	if len(bs) == 0 {
		return nil, fmt.Errorf("business %d not found", id)
	}
	b := bs[0]
	f.own = b.SubmissionCouncil == f.council

	var hist []votes.ProcessStep
	if d := odataDay(b.SubmissionDate); d != "" {
		label := pw.submitted
		detail := dayDE(d)
		if f.kind == typeParlIv && (b.SubmissionCouncil == councilNational || b.SubmissionCouncil == councilStates) {
			label, detail = w.councils[b.SubmissionCouncil], dated(d, w.filed)
		}
		hist = append(hist, votes.ProcessStep{Label: label, Detail: detail, State: votes.StepDone})
	}

	steps, otherCouncil, otherCommittee, err := c.leaveHistory(id, f, w)
	if err != nil {
		return nil, err
	}
	hist = append(hist, steps...)
	otherSide := otherCouncil
	if otherSide == 0 {
		otherSide = otherCommittee
	}

	word := w.noLeave
	if f.leave {
		word = w.leaveGiven
	}
	cur := votes.ProcessStep{Label: w.councils[f.council], Detail: dated(day, word), State: votes.StepCurrent, Verdict: votes.VerdictRejected}
	if f.leave {
		cur.Verdict = votes.VerdictAdopted
	}

	abbr, err := c.committeeAbbreviations(id)
	if err != nil {
		return nil, err
	}
	p := &votes.Process{}
	var next []votes.ProcessStep
	toOther := func(council bool) {
		next = append(next, votes.ProcessStep{Label: w.committees[o], Detail: withAbbrDetail(abbr[o], w.precheck), State: votes.StepNext})
		p.Next = withAbbr(w.nextPrecheck[o], abbr[o])
		if council {
			next = append(next, votes.ProcessStep{Label: w.councils[o], State: votes.StepNext})
		}
	}
	switch {
	case !f.leave && (f.kind == typeParlIv || otherCouncil == -1):
		cur.State, cur.Verdict = votes.StepEnded, votes.VerdictNone
		p.StatusLabel, p.Next = pw.statusHeading, pw.done
	case !f.leave && otherCouncil == 0 && otherCommittee != 1:
		toOther(true)
	case f.leave && otherSide == 1:
		drafting := votes.ProcessStep{Label: w.drafting, State: votes.StepNext}
		p.Next = w.drafting
		if f.kind == typeParlIv && (b.SubmissionCouncil == councilNational || b.SubmissionCouncil == councilStates) {
			sc := b.SubmissionCouncil
			drafting.Detail = withAbbr(w.committees[sc], abbr[sc])
			p.Next = withAbbr(w.nextDrafting[sc], abbr[sc])
		}
		next = append(next, drafting)
	case f.leave && otherSide == 0:
		toOther(f.kind == typeStandesIv)
	case f.leave && otherCouncil == 0 && otherCommittee == -1:
		// The other committee refused the leave this council has now
		// given: it examines the initiative again, and the other council
		// decides (26.404: "Vorprüfung - in Kommission des Ständerates").
		toOther(true)
	}
	hist = votes.TrimHistory(hist, votes.MaxProcessSteps-1-len(next))
	p.Steps = append(append(hist, cur), next...)
	return c.withRecorded(id, c.labels[f.v.SourceID].billNumber, f.council, f.v.Date, false, p)
}

func withAbbrDetail(abbr, text string) string {
	if abbr == "" {
		return text
	}
	return abbr + " · " + text
}

// leaveDecisions are the committees' and councils' decisions on leave before
// the vote, oldest first: the days before, and the other council's and the
// committees' on the vote's own day. A committee's decision carries no
// council; whose committee it is, the abbreviation's last letter says (see
// committeeAbbreviations).
func (c *Client) leaveDecisions(id int64, f initiativeVote) ([]leaveDecision, error) {
	day := f.v.DateString()
	bill, err := c.billOf(id, 0)
	if err != nil {
		return nil, err
	}
	rs, err := c.resolutions(bill)
	if err != nil {
		return nil, err
	}
	// The service can record this vote under the other council: 25.500, filed
	// in the Nationalrat and refused leave there on 17.12.2026, is down as the
	// Ständerat's "Keine Folge gegeben". On a parlamentarische Initiative of
	// the voting council's own, a decision of the other council on the same
	// day with the same outcome is taken for this vote as long as the service
	// has none of the voting council's.
	misfiled := 0
	if f.kind == typeParlIv && f.own {
		misfiled = resolutionNoLeave
		if f.leave {
			misfiled = resolutionLeave
		}
		for _, r := range rs {
			if odataDay(r.ResolutionDate) == day && r.Council == f.council {
				misfiled = 0
			}
		}
	}
	var out []leaveDecision
	for _, r := range rs {
		d := odataDay(r.ResolutionDate)
		if d > day || d == day && r.Council == f.council || filedNeutral[r.ResolutionID] {
			continue
		}
		if misfiled != 0 && d == day && r.Council == other(f.council) && r.ResolutionID == misfiled {
			continue
		}
		text := strings.TrimSpace(r.ResolutionText)
		ld := leaveDecision{council: r.Council, day: d, text: text}
		if r.Council != councilNational && r.Council != councilStates {
			a := strings.TrimSpace(r.CommitteeAbbreviation1)
			switch {
			case strings.HasSuffix(a, "-N"):
				ld.council = councilNational
			case strings.HasSuffix(a, "-S"), strings.HasSuffix(a, "-E"):
				ld.council = councilStates
			default:
				continue // the service's bookkeeping, not a step
			}
			ld.committee = a
		}
		ld.leave = leaveOf(r, ld.committee != "")
		if text == "" && ld.leave == 0 {
			continue
		}
		out = append(out, ld)
	}
	return out, nil
}

// leaveOf is whether a decision gives leave, 1, or refuses it, -1, by its code
// or, for a committee's, by its text; 0 where it does neither.
func leaveOf(r resolutionDTO, committee bool) int {
	switch {
	case r.ResolutionID == resolutionLeave, committee && r.ResolutionID == resolutionCommitteeDraft:
		return 1
	case r.ResolutionID == resolutionNoLeave, committee && r.ResolutionID == resolutionCommitteeRefuses:
		return -1
	case committee && reNoLeave.MatchString(r.ResolutionText):
		return -1
	case committee && reYesLeave.MatchString(r.ResolutionText):
		return 1
	}
	return 0
}

func leaveVerdict(leave int) votes.StepVerdict {
	switch leave {
	case 1:
		return votes.VerdictAdopted
	case -1:
		return votes.VerdictRejected
	}
	return votes.VerdictNone
}

// leaveHistory is the committees' and councils' decisions on leave as steps,
// and where the other council stands: its council's decision and its
// committee's, 1 for leave, -1 for none, 0 where it has taken none.
func (c *Client) leaveHistory(id int64, f initiativeVote, w pathWords) (steps []votes.ProcessStep, otherCouncil, otherCommittee int, err error) {
	ds, err := c.leaveDecisions(id, f)
	if err != nil {
		return nil, 0, 0, err
	}
	o := other(f.council)
	for _, d := range ds {
		word := d.text
		switch d.leave {
		case 1:
			word = w.leaveGiven
		case -1:
			word = w.noLeave
		}
		label, detail := w.councils[d.council], dated(d.day, word)
		if d.committee != "" {
			label, detail = w.committees[d.council], d.committee+" · "+detail
		}
		steps = append(steps, votes.ProcessStep{Label: label, Detail: detail, State: votes.StepDone, Verdict: leaveVerdict(d.leave)})
		if d.council == o && d.leave != 0 {
			if d.committee == "" {
				otherCouncil = d.leave
			} else {
				otherCommittee = d.leave
			}
		}
	}
	return steps, otherCouncil, otherCommittee, nil
}
