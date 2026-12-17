package parlamentch

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// filedPath is the status card of a vote that decides a motion or a
// postulate, in either chamber, in the words of a bill's card (see billPath):
// who filed it and when, the Bundesrat's proposal, each council's decision,
// this vote, and the steps certain to come.
//
// The steps to come are the rules read off the Nationalrat's votes of the
// Sommer- and Herbstsession 2026 (see the top of process.go), which the
// Ständerat's follow from the same law: a motion one council adopts first goes
// to the other council's committee and to the other council (Parlamentsgesetz
// Art. 121); a motion both adopt, and a postulate adopted, are transmitted to
// the Bundesrat; one rejected is done. A motion adopted as amended goes back
// to the other council or on to the Bundesrat, so its card names the next
// step only once the service has recorded it.
type filedVote struct {
	council int
	kind    string // typeMotion or typePostulat
	adopted bool
	amended bool
	v       votes.Vote
}

// The service's ResolutionIds for a council's decision on a motion or a
// postulate, beyond Annahme (20) and Ablehnung (22): "Annahme mit Änderung"
// is coded as Zustimmung (3).
var filedNeutral = map[int]bool{27: true, 29: true, 50: true, 59: true, 43: true, 66: true, 91: true, 53: true, 81: true, 82: true, 83: true, 84: true}

func (c *Client) filedPath(id int64, f filedVote) (*votes.Process, error) {
	w, pw := c.pathWords(), c.processWords()
	o := other(f.council)
	day := f.v.DateString()
	outcomes := w.motionWords
	if f.kind == typePostulat {
		outcomes = w.postulatWords
	}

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

	hist := filedOpening(b, w, day)

	decisions, first, decided, today, err := c.filedDecisions(id, f, w, outcomes)
	if err != nil {
		return nil, err
	}
	hist = append(hist, decisions...)
	// This council's own decision of the day, where the service has it
	// already, tells what the vote's labels may not: an amendment (25.4556,
	// "Annahme mit Änderung"), or an adoption that is final because the other
	// council has adopted the identical motion (25.4399).
	f.amended = f.amended || f.adopted && amended.MatchString(today) && !unamended.MatchString(today)
	final := f.adopted && identicalMotion.MatchString(today)

	// This vote's role: a motion's first reading in either council is the
	// Erstrat's or the Zweitrat's; a later one, after an amendment, is
	// neither. A postulate is decided by one council alone.
	word := outcomes.rejected
	switch {
	case f.adopted && f.amended:
		word = outcomes.amended
	case f.adopted:
		word = outcomes.adopted
	}
	detail := dated(day, word)
	erstrat := false
	if f.kind == typeMotion && !decided[f.council] && !final {
		switch {
		case first == 0:
			erstrat = true
			detail = w.first + " · " + detail
		case first != f.council:
			detail = w.second + " · " + detail
		}
	}
	cur := votes.ProcessStep{Label: w.councils[f.council], Detail: detail, State: votes.StepCurrent, Verdict: votes.VerdictAdopted}

	p := &votes.Process{}
	var next []votes.ProcessStep
	switch {
	case !f.adopted:
		cur.State, cur.Verdict = votes.StepEnded, votes.VerdictNone
		p.StatusLabel, p.Next = pw.statusHeading, pw.done
	case f.amended:
		// Back to the other council, or on to the Bundesrat where that
		// council has agreed: no rule tells, the recorded status does.
	case f.kind == typePostulat || !erstrat || final:
		next = append(next, votes.ProcessStep{Label: pw.transmitted, State: votes.StepNext})
		p.Next = pw.transmitted
	default:
		// A motion goes to the other council once the council it was filed
		// in has adopted it; one filed in the other council that reaches
		// this one first fits no rule.
		if b.SubmissionCouncil != f.council {
			return nil, none("im anderen Rat eingereichte Motion, über die dieser noch nicht entschieden hat")
		}
		abbr, err := c.committeeAbbreviations(id)
		if err != nil {
			return nil, err
		}
		next = append(next,
			votes.ProcessStep{Label: w.committees[o], Detail: abbr[o], State: votes.StepNext},
			votes.ProcessStep{Label: w.councils[o], Detail: w.second, State: votes.StepNext})
		p.Next = withAbbr(w.nextCommittee[o], abbr[o])
	}
	hist = votes.TrimHistory(hist, votes.MaxProcessSteps-1-len(next))
	p.Steps = append(append(hist, cur), next...)
	if final {
		// The council's own decision says where the motion goes, and the
		// status recorded that day can say otherwise for a while: "In
		// Kommission des Ständerats" the morning 25.4392 was adopted for
		// good, "Überwiesen an den Bundesrat" three days later.
		return p, nil
	}
	return c.withRecorded(id, c.labels[f.v.SourceID].billNumber, f.council, f.v.Date, false, p)
}

// filedOpening opens the card: when and where the business was filed, and
// the Federal Council's proposal on it, where it came before the vote.
func filedOpening(b processBusinessDTO, w pathWords, day string) []votes.ProcessStep {
	var hist []votes.ProcessStep
	if d := odataDay(b.SubmissionDate); d != "" && (b.SubmissionCouncil == councilNational || b.SubmissionCouncil == councilStates) {
		hist = append(hist, votes.ProcessStep{Label: w.councils[b.SubmissionCouncil], Detail: dated(d, w.filed), State: votes.StepDone})
	}
	if p, d := strings.TrimSpace(b.FederalCouncilProposalText), odataDay(b.FederalCouncilProposalDate); p != "" && d != "" && d < day {
		hist = append(hist, votes.ProcessStep{Label: w.federalCouncil, Detail: dated(d, w.proposes+": "+shortProposal(p)), State: votes.StepDone})
	}
	return hist
}

// filedDecisions are each council's decisions on the business before the
// vote, as steps, in order: the days before, and the other council's on the
// vote's own day. first is the council that decided first, a motion's
// Erstrat, and decided which councils have.
func (c *Client) filedDecisions(id int64, f filedVote, w pathWords, outcomes filedOutcomes) (steps []votes.ProcessStep, first int, decided [3]bool, today string, err error) {
	day := f.v.DateString()
	bill, err := c.billOf(id, c.labels[f.v.SourceID].billNumber)
	if err != nil {
		return nil, 0, decided, "", err
	}
	rs, err := c.resolutions(bill)
	if err != nil {
		return nil, 0, decided, "", err
	}
	for _, r := range rs {
		d := odataDay(r.ResolutionDate)
		if d == day && r.Council == f.council {
			today = strings.TrimSpace(r.ResolutionText)
		}
		if r.Council != councilNational && r.Council != councilStates || d > day || d == day && r.Council == f.council || filedNeutral[r.ResolutionID] {
			continue
		}
		var word string
		switch r.ResolutionID {
		case resolutionAdopted:
			word = outcomes.adopted
		case resolutionRejected:
			word = outcomes.rejected
		case resolutionAgreed:
			word = outcomes.amended
		default:
			// Any other decision is shown in the service's words.
			if word = strings.TrimSpace(r.ResolutionText); word == "" {
				continue
			}
		}
		detail := dated(d, word)
		switch {
		case f.kind != typeMotion:
		case first == 0:
			first = r.Council
			detail = w.first + " · " + detail
		case r.Council != first && !decided[r.Council]:
			detail = w.second + " · " + detail
		}
		decided[r.Council] = true
		steps = append(steps, votes.ProcessStep{Label: w.councils[r.Council], Detail: detail, State: votes.StepDone, Verdict: codeVerdict(r.ResolutionID)})
	}
	return steps, first, decided, today, nil
}

// identicalMotion matches the decision on a motion the other council has
// adopted in the same words: "Definitive Annahme. Der andere Rat hat die
// gleich lautende Motion angenommen.", this adoption final. Not "Annahme im
// Erstrat. Der andere Rat hat die gleich lautende Motion abgelehnt." (24.3824).
var identicalMotion = regexp.MustCompile(`(?i)^\s*(definitive annahme|adoption définitive|adozione definitiva)\b`)

// The Federal Council's proposal on a motion or a postulate, in the short
// words the service uses for its newer businesses: "Der Bundesrat beantragt
// die Ablehnung der Motion." is "Ablehnung". A partial proposal stays as it is.
var standardProposals = []struct {
	re   *regexp.Regexp
	word string
}{
	{regexp.MustCompile(`^Der Bundesrat beantragt die Annahme (der Motion|des Postulates?)\.$`), "Annahme"},
	{regexp.MustCompile(`^Der Bundesrat beantragt die Ablehnung (der Motion|des Postulates?)\.$`), "Ablehnung"},
	{regexp.MustCompile(`^Le Conseil fédéral propose d['’]accepter (la motion|le postulat)\.$`), "Adoption"},
	{regexp.MustCompile(`^Le Conseil fédéral propose de rejeter (la motion|le postulat)\.$`), "Rejet"},
	{regexp.MustCompile(`^Il Consiglio federale propone di accogliere (la mozione|il postulato)\.$`), "Accogliere"},
	{regexp.MustCompile(`^Il Consiglio federale propone di respingere (la mozione|il postulato)\.$`), "Respingere"},
}

func shortProposal(p string) string {
	for _, s := range standardProposals {
		if s.re.MatchString(p) {
			return s.word
		}
	}
	return p
}
