package parlamentch

import (
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// billPath is the status card of a bill's Gesamt- or Schlussabstimmung, in
// either chamber: the path the bill took through both, the vote's own step,
// and the steps certain to come (#202, benchmarked on 25.058's four cards).
//
// The path is read off the service's decisions on the bill (Resolution), which
// name the procedure's stages by code whatever the language:
//
//   - the Erstrat's reading: "Beschluss gemäss Entwurf" (62), "Beschluss
//     abweichend vom Entwurf" (52), "Nichteintreten" (67, 63);
//   - the Zweitrat's: "Zustimmung" (3) or "Abweichung" (37);
//   - the Differenzbereinigung, each council's 3 or 37 after that;
//   - the Einigungskonferenz, "Beschluss gemäss Antrag der Einigungskonferenz"
//     (47);
//   - the Schlussabstimmungen, read off the votes themselves, since the
//     service records the decision (36, 56) hours after the vote.
//
// A decision of any other kind — a Rückweisung an den Bundesrat, a
// Sistierung, a rejected conference proposal — is a step of its own, in the
// service's words, where it fell: it is past at the vote, since a bill takes
// its Gesamt- or Schlussabstimmung only once it is back on the stages above.
// The steps to come do not change for it: they follow from the vote and the
// law. Only a path whose stages cannot be told apart gets no card: a second
// reading of the Erstrat before the Zweitrat's, a decision after the
// Einigungskonferenz.
//
// A step to come is shown only where it is certain. Some are by law: after a
// Gesamtabstimmung as Erstrat the other chamber's committee and the other
// chamber deliberate (Parlamentsgesetz Art. 74, 85); a federal law or ordinance
// adopted in both is put to a Schlussabstimmung in both (Art. 81), on the same
// day; a federal law is open to the referendum for 100 days after its
// publication (BV Art. 141). One is recorded: the Differenzbereinigung follows
// the Zweitrat's reading only once the service records its "Abweichung" or the
// bill's return to the Erstrat's committee. Nothing else is guessed.
type pathVote struct {
	council    int // the chamber that voted: councilNational or councilStates
	final      bool
	adopted    bool
	at         time.Time // when the vote ended, in Zürich
	yes, no    int
	billNumber int64
	// fromFederalCouncil opens the path with the Bundesrat's message.
	fromFederalCouncil bool
	// ownRules marks an initiative's bill, which a council may decide alone
	// where it is on its own rules or committees, and which the service
	// tells apart from no other bill (see the rules in process.go): as
	// Erstrat, the other chamber is not certain to follow, and the card
	// shows no step to come until the service records one (withRecorded).
	ownRules bool
}

// The service's ResolutionIds the path reads, beyond those in process.go.
const (
	resolutionAsDraft      = 62
	resolutionChangedDraft = 52
	resolutionNotEntered   = 67
	resolutionOverallNo    = 63 // Ablehnung in der Gesamtabstimmung (= Nichteintreten)
	// resolutionOverallNoText is ours: overallNoText, a rejection in the
	// Gesamtabstimmung the service left uncoded. It is a first reading as 63
	// is, worded as the service words it.
	resolutionOverallNoText = -63
	resolutionAgreed        = 3
	resolutionDeviation     = 37
	resolutionConference    = 47
	resolutionFinalYes      = 36
	resolutionFinalNo       = 56
)

// pathNeutral are the decisions on a bill that leave its path as the stages
// tell it: the assignment to a committee, the start or continuation of a
// debate, Eintreten, the urgency clause, a Rückweisung an die Kommission
// rejected or taken (the committee deliberates again, the stages stay), a
// debate put off, and the like.
var pathNeutral = map[int]bool{
	66: true, 91: true, 53: true, 68: true, 61: true, 33: true, 60: true,
	29: true, 43: true, 59: true, 15: true, 50: true, 81: true, 87: true, 88: true,
}

// The service's BusinessStatusIds for a bill in a council's committee, and
// for that committee's deliberation finished.
const (
	statusInCommitteeNational = 208
	statusInCommitteeStates   = 206
	statusCommitteeNationalOK = 231
	statusCommitteeStatesOK   = 230
)

var (
	committeeStart = [3]int{0, statusInCommitteeNational, statusInCommitteeStates}
	committeeEnd   = [3]int{0, statusCommitteeNationalOK, statusCommitteeStatesOK}
)

func other(council int) int { return 3 - council }

// reading is one council's decision on the bill as a stage of its path.
type reading struct {
	council int
	day     string
	code    int
	text    string // the service's ResolutionText, for a decision outside the stages
}

// billStages are the stages of a bill's path before a vote.
type billStages struct {
	first, second *reading
	diffs         []reading
	conference    []reading
	// others are the council decisions outside the stages, each with the
	// service's text, as their own steps (see billPath).
	others []reading
}

// stagesOf reads a bill's decisions into its stages. Only the decisions the
// vote follows count: those of the days before, and those the other chamber
// took on the vote's own day. The vote's own chamber's decision of the day is
// returned apart, as today, since it is the vote's.
func stagesOf(rs []resolutionDTO, v pathVote) (st billStages, today *reading, err error) {
	day := v.at.Format("2006-01-02")
	for _, r := range rs {
		if r.Council != councilNational && r.Council != councilStates {
			continue
		}
		d := odataDay(r.ResolutionDate)
		if d > day {
			continue
		}
		code := r.ResolutionID
		if code == 0 && overallNoText.MatchString(r.ResolutionText) {
			code = resolutionOverallNoText
		}
		if code == resolutionFinalYes || code == resolutionFinalNo {
			continue // read off the votes; see finalOf
		}
		if pathNeutral[code] {
			continue
		}
		rd := reading{council: r.Council, day: d, code: code}
		if d == day && r.Council == v.council {
			if code == resolutionAgreed || code == resolutionDeviation {
				today = &rd
			}
			continue
		}
		switch code {
		case resolutionAsDraft, resolutionChangedDraft, resolutionNotEntered, resolutionOverallNo, resolutionOverallNoText, resolutionAgreed, resolutionDeviation:
			switch {
			case st.first == nil:
				st.first = &rd
			case st.second == nil && r.Council != st.first.council:
				st.second = &rd
			case st.second == nil:
				return st, nil, fmt.Errorf("a second reading of the Erstrat (%d) before the Zweitrat's", code)
			case code == resolutionAgreed || code == resolutionDeviation:
				if len(st.conference) > 0 {
					return st, nil, fmt.Errorf("a decision (%d) after the Einigungskonferenz", code)
				}
				st.diffs = append(st.diffs, rd)
			default:
				return st, nil, fmt.Errorf("decision %d after both readings", code)
			}
		case resolutionConference:
			st.conference = append(st.conference, rd)
		default:
			if rd.text = strings.TrimSpace(r.ResolutionText); rd.text != "" {
				st.others = append(st.others, rd)
			}
		}
	}
	return st, today, nil
}

// overallNoText is an Ablehnung in der Gesamtabstimmung the service left
// uncoded: 26.041's first two bills, rejected by the Nationalrat as Erstrat on
// 03.12.2026, carry the text alone, without the "(= Nichteintreten)" of the
// coded 63, which a rejected Voranschlag is not: its rejection is a
// Rückweisung an den Bundesrat (see processWords.overallRejected).
var overallNoText = regexp.MustCompile(`(?i)^\s*(ablehnung in der gesamtabstimmung|rejet au vote sur l['’]ensemble|reiezione nella votazione sul complesso)\b`)

// firstWord and secondWord say what each chamber's first reading did to the
// bill. The service has coded the Erstrat's reading 37 and 3 as well (26.046,
// 15.09.2026): an Erstrat that deviates from the draft has changed it.
func (w pathWords) firstWord(code int) string {
	switch code {
	case resolutionChangedDraft, resolutionDeviation:
		return w.changedDraft
	case resolutionNotEntered, resolutionOverallNo:
		return w.notEntered
	case resolutionOverallNoText:
		return w.overallNo
	}
	return w.adopted
}

func (w pathWords) secondWord(code int) string {
	switch code {
	case resolutionDeviation, resolutionChangedDraft:
		return w.withDiffs
	case resolutionAgreed:
		return w.agreed
	case resolutionNotEntered, resolutionOverallNo:
		return w.notEntered
	case resolutionOverallNoText:
		return w.overallNo
	}
	return w.adopted
}

// finalVote is a council's Schlussabstimmung on the bill, as the other
// chamber's card needs it.
type finalVote struct {
	adopted bool
	at      time.Time // zero where only the service's decision dates it
	yes, no int
	tally   bool
}

func (f finalVote) detail(w pathWords, day string) string {
	word := w.rejected
	if f.adopted {
		word = w.adopted
	}
	if f.tally {
		word += fmt.Sprintf(", %d:%d", f.yes, f.no)
	}
	return dated(day, word)
}

// dayRange is two days as the cards print a span: "16.–28.09.2026",
// "01.07.–06.10.2025", "12.12.2025–03.03.2026", or one day.
func dayRange(from, to string) string {
	if from == to || to == "" {
		return dayDE(from)
	}
	if len(from) != 10 || len(to) != 10 {
		return dayDE(from) + "–" + dayDE(to)
	}
	switch {
	case from[:7] == to[:7]:
		return from[8:10] + ".–" + dayDE(to)
	case from[:4] == to[:4]:
		return from[8:10] + "." + from[5:7] + ".–" + dayDE(to)
	}
	return dayDE(from) + "–" + dayDE(to)
}

// pathData is what the service says about a bill that its card is drawn from.
type pathData struct {
	submitted string // the business's SubmissionDate, the Bundesrat's message
	bill      billDTO
	stages    billStages
	today     *reading
	statuses  []businessStatusDTO
	abbr      [3]string // each council's committee, as Preconsultation abbreviates it
	other     *finalVote
	bills     int // the business's numbered bills
}

func (c *Client) billPath(id int64, v pathVote) (*votes.Process, error) {
	d, err := c.pathData(id, v)
	if err != nil {
		return nil, err
	}
	p, err := buildPath(c.pathWords(), c.processWords(), d, v)
	if err != nil || v.final {
		// Both Schlussabstimmungen are on one day, and the status after
		// the second is recorded that day too: the first's card would
		// take it for its own.
		return p, err
	}
	return c.withRecorded(id, v.billNumber, v.council, v.at, d.bills > 1, p)
}

func (c *Client) pathData(id int64, v pathVote) (pathData, error) {
	var d pathData
	var bs []processBusinessDTO
	if err := c.get("/Business", query{
		"$filter": fmt.Sprintf("Language eq '%s' and ID eq %d", c.odataLanguage(), id),
		"$select": "SubmissionCouncil,FederalCouncilProposalText,FederalCouncilProposalDate,SubmissionDate",
	}, &bs); err != nil {
		return d, err
	}
	if len(bs) == 0 {
		return d, fmt.Errorf("business %d not found", id)
	}
	d.submitted = odataDay(bs[0].SubmissionDate)

	bill, err := c.billOf(id, v.billNumber)
	if err != nil {
		return d, err
	}
	d.bill, d.bills = bill, c.billCounts[id]
	rs, err := c.resolutions(bill)
	if err != nil {
		return d, err
	}
	st, today, err := stagesOf(rs, v)
	if err != nil {
		return d, none("Beschluss ausserhalb der Stationen eines Entwurfs: " + err.Error())
	}
	d.stages, d.today = st, today

	// Without the statuses the card loses the committee's dates and the
	// recorded Differenzbereinigung, not the card.
	if d.statuses, err = c.statuses(id); err != nil {
		log.Printf("⚠️  parlamentch: no status history for %d, the card goes without it: %v", id, err)
		d.statuses = nil
	}
	if d.abbr, err = c.committeeAbbreviations(id); err != nil {
		return d, err
	}
	if v.final {
		f, ok, err := c.finalOf(id, bill, other(v.council), v.at, rs)
		if errors.Is(err, errUnclearFinal) {
			return d, none(err.Error())
		}
		if err != nil {
			return d, err
		}
		if ok {
			d.other = &f
		}
	}
	return d, nil
}

// buildPath draws the card from what the service said; it fetches nothing.
func buildPath(w pathWords, pw processWords, d pathData, v pathVote) (*votes.Process, error) {
	pb := &pathBuilder{w: w, pw: pw, d: d, v: v, p: &votes.Process{}, bundesrat: -1, committeeDone: -1, diffs: -1, conf: -1}
	if v.fromFederalCouncil && d.submitted != "" && d.submitted < v.day() {
		pb.bundesrat = len(pb.hist)
		pb.add(d.submitted, votes.ProcessStep{Label: w.federalCouncil, Detail: dated(d.submitted, w.message), State: votes.StepDone})
	}
	var err error
	if v.final {
		err = pb.finalVote()
	} else {
		err = pb.overallVote()
	}
	if err != nil {
		return nil, err
	}
	pb.insertOthers()
	pb.fit()
	pb.p.Steps = append(append(pb.hist, pb.cur), pb.next...)
	return pb.p, nil
}

func (v pathVote) day() string { return v.at.Format("2006-01-02") }

// pathBuilder holds a card while buildPath draws it: the history, the vote's
// step and the steps to come, and where in the history the steps are that
// fit may drop or merge (-1 where there is none).
type pathBuilder struct {
	w    pathWords
	pw   processWords
	d    pathData
	v    pathVote
	p    *votes.Process
	hist []votes.ProcessStep
	days []string // the day each step of hist is placed by, for insertOthers
	cur  votes.ProcessStep
	next []votes.ProcessStep

	bundesrat, committeeDone, diffs, conf int
}

// add appends a step to the history, placed at day.
func (pb *pathBuilder) add(day string, s votes.ProcessStep) {
	pb.hist = append(pb.hist, s)
	pb.days = append(pb.days, day)
}

// insertOthers places each decision outside the stages in the history by its
// day: after the steps of its day and before the first of a later one. The
// committee before the vote is placed on the vote's day, so a decision comes
// before it. A step's index that fit uses moves with it.
func (pb *pathBuilder) insertOthers() {
	for _, r := range pb.d.stages.others {
		i := len(pb.hist)
		for j, d := range pb.days {
			if d > r.day {
				i = j
				break
			}
		}
		s := votes.ProcessStep{Label: pb.w.councils[r.council], Detail: dated(r.day, r.text), State: votes.StepDone}
		pb.hist = append(pb.hist[:i], append([]votes.ProcessStep{s}, pb.hist[i:]...)...)
		pb.days = append(pb.days[:i], append([]string{r.day}, pb.days[i:]...)...)
		for _, j := range []*int{&pb.bundesrat, &pb.committeeDone, &pb.diffs, &pb.conf} {
			if *j >= i {
				*j++
			}
		}
	}
}

// finals reports whether the bill is certain to see a Schlussabstimmung once
// adopted: a federal law or an ordinance (see the rules in process.go).
func (pb *pathBuilder) finals() bool {
	return takesFinals(pb.d.bill.BillType)
}

func (pb *pathBuilder) committee(council int) votes.ProcessStep {
	w, d := pb.w, pb.d
	detail := w.preconsultation
	if from, to := d.committeeSpan(council, pb.v.at); from != "" && to != "" {
		detail += " " + dayRange(from, to)
	}
	if a := d.abbr[council]; a != "" {
		detail = a + " · " + detail
	}
	return votes.ProcessStep{Label: w.committees[council], Detail: detail, State: votes.StepDone}
}

// overallVote draws a Gesamtabstimmung, as Erstrat or as Zweitrat.
func (pb *pathBuilder) overallVote() error {
	w, d, v, st := pb.w, pb.d, pb.v, pb.d.stages
	c, o := v.council, other(v.council)
	var role string
	switch {
	case st.first == nil:
		role = w.first
	case st.first.council != c && st.second == nil:
		role = w.second
		pb.add(st.first.day, readingStep(w, w.first, *st.first, w.firstWord(st.first.code)))
	default:
		return none("Gesamtabstimmung nach den ersten Lesungen beider Räte: keine Regel")
	}
	pb.committeeDone = len(pb.hist)
	pb.add(v.day(), pb.committee(c))

	word, verdict := w.rejected, votes.VerdictRejected
	if v.adopted {
		word, verdict = w.adopted, votes.VerdictAdopted
		if role == w.second && d.today != nil {
			word = w.secondWord(d.today.code)
		}
	}
	pb.cur = votes.ProcessStep{Label: w.councils[c], Detail: role + " · " + dated(v.day(), w.overall+": "+word), State: votes.StepCurrent, Verdict: verdict}
	pb.p.VoteAbout = pb.pw.overallAbout

	switch {
	case role == w.first && v.ownRules:
	case role == w.first:
		// The other chamber deliberates the bill, adopted or rejected: a
		// rejection counts as Nichteintreten, on which it decides too.
		pb.next = append(pb.next,
			votes.ProcessStep{Label: w.committees[o], Detail: d.abbr[o], State: votes.StepNext},
			votes.ProcessStep{Label: w.councils[o], Detail: w.second, State: votes.StepNext})
		pb.p.Next = withAbbr(w.nextCommittee[o], d.abbr[o])
		if v.adopted && pb.finals() {
			pb.next = append(pb.next, votes.ProcessStep{Label: w.finalsBoth, State: votes.StepNext})
		}
	case v.adopted:
		e := st.first.council
		agreed := d.today != nil && d.today.code == resolutionAgreed
		if !agreed && d.diffsRecorded(e, v.at) {
			pb.next = append(pb.next, votes.ProcessStep{Label: w.diffs, Detail: w.firstIn + " " + withAbbr(w.committees[e], d.abbr[e]), State: votes.StepNext})
			pb.p.Next = withAbbr(w.nextDiffs[e], d.abbr[e])
		}
		if pb.finals() {
			pb.next = append(pb.next, votes.ProcessStep{Label: w.finalsBoth, State: votes.StepNext})
			if pb.p.Next == "" {
				pb.p.StatusLabel, pb.p.Next = pb.pw.pendingHeading, pb.pw.pendingFinal
			}
		}
		// An einfacher Bundesbeschluss both chambers agree on is done: it
		// takes no Schlussabstimmung. The business is, where it is its only
		// bill; another goes on (23.073, a Bundesgesetz beside it).
		if agreed && d.bill.BillType == billTypeSimpleDecree && d.bills <= 1 {
			pb.cur.State = votes.StepCompleted
			pb.p.StatusLabel, pb.p.Next = pb.pw.statusHeading, pb.pw.done
		}
	}
	return nil
}

// finalVote draws a Schlussabstimmung, the first of the two or the second.
func (pb *pathBuilder) finalVote() error {
	w, pw, d, v, st := pb.w, pb.pw, pb.d, pb.v, pb.d.stages
	c, o := v.council, other(v.council)
	if st.first == nil || st.second == nil {
		return none("Schlussabstimmung ohne die Lesungen beider Räte")
	}
	pb.add(st.first.day, readingStep(w, w.first, *st.first, w.firstWord(st.first.code)))
	pb.add(st.second.day, readingStep(w, w.second, *st.second, w.secondWord(st.second.code)))
	if len(st.diffs) > 0 {
		pb.diffs = len(pb.hist)
		pb.add(st.diffs[0].day, votes.ProcessStep{Label: w.diffs, Detail: d.diffsDetail(w), State: votes.StepDone})
	}
	if len(st.conference) > 0 {
		pb.conf = len(pb.hist)
		detail := dayDE(st.conference[len(st.conference)-1].day)
		verdict := votes.VerdictNone
		if conferenceBoth(st.conference) {
			detail += " · " + w.conferenceBoth
			verdict = votes.VerdictAdopted
		}
		pb.add(st.conference[0].day, votes.ProcessStep{Label: w.conference, Detail: detail, State: votes.StepDone, Verdict: verdict})
	}
	before := d.other != nil && (d.other.at.IsZero() || d.other.at.Before(v.at))
	if before {
		verdict := votes.VerdictAdopted
		if !d.other.adopted {
			verdict = votes.VerdictRejected
		}
		pb.add(v.day(), votes.ProcessStep{Label: w.finals[o], Detail: d.other.detail(w, v.day()), State: votes.StepDone, Verdict: verdict})
	}
	pb.cur = votes.ProcessStep{Label: w.finals[c], Detail: finalVote{adopted: v.adopted, yes: v.yes, no: v.no, tally: v.yes+v.no > 0}.detail(w, v.day())}
	pb.p.VoteAbout = pw.finalAbout
	switch {
	case !v.adopted:
		pb.cur.State = votes.StepEnded
		pb.p.StatusLabel, pb.p.Next = pw.statusHeading, pw.done
	case before && !d.other.adopted:
		return none("Schlussabstimmung angenommen, die des anderen Rats abgelehnt: keine Regel")
	case before:
		pb.cur.State = votes.StepCompleted
		pb.p.StatusLabel, pb.p.Next = pw.statusHeading, w.doneParliament
		if d.bill.BillType == billTypeLaw {
			pb.next = append(pb.next, votes.ProcessStep{Label: w.referendum, Detail: w.referendumDays, State: votes.StepNext})
			pb.p.Next = w.doneReferendum
		}
	default:
		pb.cur.State, pb.cur.Verdict = votes.StepCurrent, votes.VerdictAdopted
		pb.next = append(pb.next, votes.ProcessStep{Label: w.finals[o], Detail: dayDE(v.day()), State: votes.StepNext})
		pb.p.Next = w.nextFinal[o]
	}
	return nil
}

// fit makes the card fit votes.MaxProcessSteps: the Bundesrat's message goes
// first, then the Differenzbereinigung and the conference are printed as the
// one stretch of the path they are, then the committee before the vote, then
// the committee to come; only then is the oldest history cut.
func (pb *pathBuilder) fit() {
	fits := func() bool { return len(pb.hist)+1+len(pb.next) <= votes.MaxProcessSteps }
	drop := func(i int) {
		pb.hist = append(pb.hist[:i], pb.hist[i+1:]...)
		for _, j := range []*int{&pb.committeeDone, &pb.diffs, &pb.conf} {
			if *j > i {
				*j--
			}
		}
	}
	if !fits() && pb.bundesrat >= 0 {
		drop(pb.bundesrat)
	}
	if !fits() && pb.diffs >= 0 && pb.conf >= 0 {
		pb.hist = mergeConference(pb.w, pb.d, pb.hist, pb.diffs, pb.conf)
	}
	if !fits() && pb.committeeDone >= 0 {
		drop(pb.committeeDone)
	}
	if !fits() && !pb.v.final && len(pb.next) > 0 && pb.next[0].Label == pb.w.committees[other(pb.v.council)] {
		pb.next = pb.next[1:]
	}
	pb.hist = votes.TrimHistory(pb.hist, votes.MaxProcessSteps-1-len(pb.next))
}

func readingStep(w pathWords, role string, r reading, word string) votes.ProcessStep {
	return votes.ProcessStep{Label: w.councils[r.council], Detail: role + " · " + dated(r.day, word), State: votes.StepDone, Verdict: codeVerdict(r.code)}
}

// codeVerdict is the verdict of a council's decision before the vote, by the
// service's ResolutionId: adopted, with or without changes, rejected, which
// not entering into the business is too, or none for any other code (see
// votes.ProcessStep.Verdict).
func codeVerdict(code int) votes.StepVerdict {
	switch code {
	case resolutionAdopted, resolutionLeave, resolutionAsDraft, resolutionChangedDraft, resolutionAgreed, resolutionDeviation, resolutionConference, resolutionFinalYes:
		return votes.VerdictAdopted
	case resolutionRejected, resolutionNoLeave, resolutionNotEntered, resolutionOverallNo, resolutionOverallNoText, resolutionFinalNo:
		return votes.VerdictRejected
	}
	return votes.VerdictNone
}

func withAbbr(text, abbr string) string {
	if abbr == "" {
		return text
	}
	return text + " (" + abbr + ")"
}

func conferenceBoth(rs []reading) bool {
	seen := map[int]bool{}
	for _, r := range rs {
		seen[r.council] = true
	}
	return seen[councilNational] && seen[councilStates]
}

// diffsDetail is the Differenzbereinigung's step: its span and either how many
// rounds each council took, or, where it settled the bill, that it did.
func (d pathData) diffsDetail(w pathWords) string {
	ds := d.stages.diffs
	span := dayRange(ds[0].day, ds[len(ds)-1].day)
	if ds[len(ds)-1].code == resolutionAgreed && len(d.stages.conference) == 0 {
		return span + " · " + w.resolved
	}
	n := [3]int{}
	for _, r := range ds {
		n[r.council]++
	}
	if n[councilNational] == n[councilStates] {
		return span + " · " + w.rounds(n[councilNational], 0, 0)
	}
	return span + " · " + w.rounds(0, n[councilNational], n[councilStates])
}

// mergeConference prints the Differenzbereinigung and the conference as one
// step, for a card that has no room for both.
func mergeConference(w pathWords, d pathData, hist []votes.ProcessStep, diffs, conf int) []votes.ProcessStep {
	st := d.stages
	detail := dayRange(st.diffs[0].day, st.conference[len(st.conference)-1].day)
	if conferenceBoth(st.conference) {
		detail += " · " + w.resolved
	}
	merged := votes.ProcessStep{Label: w.diffsConference, Detail: detail, State: votes.StepDone}
	// A decision placed between the two (see insertOthers) stays, after the
	// stretch it fell in.
	out := append([]votes.ProcessStep{}, hist[:diffs]...)
	out = append(out, merged)
	out = append(out, hist[diffs+1:conf]...)
	return append(out, hist[conf+1:]...)
}

// committeeSpan is when a council's committee deliberated the bill before the
// vote, by the business's statuses: the last "In Kommission" of that council
// before it and the first "Beratung in Kommission abgeschlossen" after that.
// Either is "" where the service has none; it often records no close.
func (d pathData) committeeSpan(council int, at time.Time) (from, to string) {
	var start time.Time
	for _, s := range d.statuses {
		if t := parseODataDate(s.BusinessStatusDate); s.BusinessStatusID == committeeStart[council] && t.Before(at) && t.After(start) {
			start = t
		}
	}
	if start.IsZero() {
		return "", ""
	}
	var end time.Time
	for _, s := range d.statuses {
		if t := parseODataDate(s.BusinessStatusDate); s.BusinessStatusID == committeeEnd[council] && t.After(start) && t.Before(at) && (end.IsZero() || t.Before(end)) {
			end = t
		}
	}
	if end.IsZero() {
		return start.In(zurich).Format("2006-01-02"), ""
	}
	return start.In(zurich).Format("2006-01-02"), end.In(zurich).Format("2006-01-02")
}

// diffsRecorded reports whether the service has recorded the bill's return to
// the Erstrat for the Differenzbereinigung since the Zweitrat's vote: the
// Zweitrat's "Abweichung" on the day, or the Erstrat's committee taking the
// bill up again that day. A later day's status is left out, as stagesOf
// leaves out a later day's decision: a card drawn later says what was known
// on the vote's day.
func (d pathData) diffsRecorded(erstrat int, at time.Time) bool {
	if d.today != nil && d.today.code == resolutionDeviation {
		return true
	}
	// By day, not by instant: a status entered the next morning can be dated
	// on the vote's day at the clock time of its entry, before the vote it
	// follows (26.059, 08:48 for a vote at 10:10).
	day := at.Format("2006-01-02")
	for _, s := range d.statuses {
		if s.BusinessStatusID == committeeStart[erstrat] && parseODataDate(s.BusinessStatusDate).In(zurich).Format("2006-01-02") == day {
			return true
		}
	}
	return false
}

// statuses is the business's status history, in the post's language.
func (c *Client) statuses(id int64) ([]businessStatusDTO, error) {
	var ss []businessStatusDTO
	err := c.get("/BusinessStatus", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "BusinessStatusId,BusinessStatusName,BusinessStatusDate",
	}, &ss)
	return ss, err
}

// committeeAbbreviations is each council's committee for the business, as
// Preconsultation abbreviates it: "KVF-N" and "KVF-S", "CTT-N" and "CTT-E".
// The council is read off the abbreviation's last letter, which is the same
// in every language for the Nationalrat and "S" or "E" for the Ständerat;
// the committee's name ends in the council's, accented in one language and
// not in another.
func (c *Client) committeeAbbreviations(id int64) ([3]string, error) {
	var out [3]string
	var pcs []preconsultationDTO
	if err := c.get("/Preconsultation", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
	}, &pcs); err != nil {
		return out, err
	}
	for _, p := range pcs {
		a := strings.TrimSpace(p.Abbreviation1)
		council := 0
		switch {
		case strings.HasSuffix(a, "-N"):
			council = councilNational
		case strings.HasSuffix(a, "-S"), strings.HasSuffix(a, "-E"):
			council = councilStates
		}
		if council > 0 && out[council] == "" {
			out[council] = a
		}
	}
	return out, nil
}

// finalOf is council's Schlussabstimmung on the bill on the day of at, where
// it has been held.
//
// The Nationalrat's is read off its Vote, with the tally from its Voting. The
// Ständerat's is read off its Abstimmungsprotokoll, which the Bulletin names
// within minutes (see Staenderat); where the protocol cannot be found, the
// service's decision "Annahme" or "Ablehnung in der Schlussabstimmung" says
// how it went without the tally, once recorded.
func (c *Client) finalOf(id int64, bill billDTO, council int, at time.Time, rs []resolutionDTO) (finalVote, bool, error) {
	day := at.Format("2006-01-02")
	var f finalVote
	var ok bool
	var err error
	if council == councilNational {
		f, ok, err = c.nationalratFinal(id, bill, day)
	} else {
		f, ok, err = c.standeratFinal(id, bill, day)
	}
	if err != nil || ok {
		return f, ok, err
	}
	for _, r := range rs {
		if r.Council == council && odataDay(r.ResolutionDate) == day && (r.ResolutionID == resolutionFinalYes || r.ResolutionID == resolutionFinalNo) {
			return finalVote{adopted: r.ResolutionID == resolutionFinalYes}, true, nil
		}
	}
	return finalVote{}, false, nil
}

func (c *Client) nationalratFinal(id int64, bill billDTO, day string) (finalVote, bool, error) {
	var vs []voteDTO
	if err := c.get("/Vote", query{
		"$filter": fmt.Sprintf("Language eq 'DE' and BusinessNumber eq %d", id),
		"$select": "ID,BillNumber,Subject,MeaningYes,MeaningNo,VoteEnd",
	}, &vs); err != nil {
		return finalVote{}, false, err
	}
	var found []voteDTO
	for _, r := range vs {
		end := parseODataDate(r.VoteEnd)
		if !isFinalVote(deref(r.Subject)) || end.Format("2006-01-02") != day {
			continue
		}
		// A vote that names no bill, on a business of several, may be a
		// repetition of this bill's (25.059's 38971 replaced 38953): it
		// counts as a candidate, and makes the vote unclear.
		if sameBill(r.BillNumber, bill, c.billCounts[id]) || r.BillNumber == 0 {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return finalVote{}, false, nil
	case 1:
	default:
		return finalVote{}, false, fmt.Errorf("%w: %d Schlussabstimmungen des Nationalrats am Tag", errUnclearFinal, len(found))
	}
	r := found[0]
	if !adoptsBill(deref(r.MeaningYes)) {
		return finalVote{}, false, fmt.Errorf("%w: Ja bedeutet nicht die Annahme (%s)", errUnclearFinal, deref(r.MeaningYes))
	}
	yes, err := c.count("/Voting", fmt.Sprintf("Language eq 'DE' and IdVote eq %d and Decision eq 1", r.ID))
	if err != nil {
		return finalVote{}, false, err
	}
	no, err := c.count("/Voting", fmt.Sprintf("Language eq 'DE' and IdVote eq %d and Decision eq 2", r.ID))
	if err != nil {
		return finalVote{}, false, err
	}
	return finalVote{adopted: yes > no, at: parseODataDate(r.VoteEnd), yes: yes, no: no, tally: true}, true, nil
}

// errUnclearFinal is the other chamber's Schlussabstimmung where the votes do
// not say which was the bill's: repeated, or one naming no bill on a business
// of several, or one whose Ja did not adopt it. The card is not drawn: it
// would have to guess whether the other chamber has voted.
var errUnclearFinal = errors.New("the other chamber's Schlussabstimmung is unclear")

// sameBill reports whether a vote numbered billNumber was on bill: the same
// number, or none on a business with one numbered bill.
func sameBill(billNumber int64, bill billDTO, numbered int) bool {
	return billNumber == bill.BillNumber || billNumber == 0 && numbered <= 1
}

func (c *Client) standeratFinal(id int64, bill billDTO, day string) (finalVote, bool, error) {
	var rows []transcriptDTO
	if err := c.get("/Transcript", query{
		"$filter": fmt.Sprintf("Language eq 'DE' and Type eq 2 and MeetingCouncilAbbreviation eq 'S' and VoteId ne null and VoteBusinessNumber eq %d and MeetingDate eq '%s'",
			id, strings.ReplaceAll(day, "-", "")),
		"$select": "ID,VoteId,IdSession,MeetingDate,VoteBusinessNumber",
	}, &rows); err != nil {
		return finalVote{}, false, err
	}
	var found []*srProtocol
	for _, r := range rows {
		voteID, err1 := strconv.ParseInt(strings.TrimSpace(r.VoteID), 10, 64)
		session, err2 := strconv.ParseInt(strings.TrimSpace(r.IdSession), 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		lp, err := c.legislatureOf(session)
		if err != nil {
			return finalVote{}, false, err
		}
		res, online, err := c.readProtocol(srProtocolURL(c.srProtocolBase(), lp, voteID))
		if err != nil {
			return finalVote{}, false, err
		}
		p := res.p
		if !online || res.err != nil || p == nil || srVoteKind(p.Subject) != "Schlussabstimmung" {
			continue
		}
		if sameBill(p.Bill, bill, c.billCounts[id]) || p.Bill == 0 {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return finalVote{}, false, nil
	case 1:
	default:
		return finalVote{}, false, fmt.Errorf("%w: %d Schlussabstimmungen des Ständerats am Tag", errUnclearFinal, len(found))
	}
	p := found[0]
	if !srPlainMeaning(p.MeaningYes, p.MeaningNo) {
		return finalVote{}, false, fmt.Errorf("%w: Ja bedeutet nicht die Annahme (%s)", errUnclearFinal, p.MeaningYes)
	}
	yes, no := p.Totals["+"], p.Totals["-"]
	return finalVote{adopted: yes > no, at: p.Time, yes: yes, no: no, tally: true}, true, nil
}

// legislatureOf is a session's legislative period, which a Ständerat
// protocol's path is numbered by.
func (c *Client) legislatureOf(session int64) (int64, error) {
	if lp, ok := c.legislatures[session]; ok {
		return lp, nil
	}
	var rows []sessionDTO
	if err := c.get("/Session", query{
		"$filter": fmt.Sprintf("Language eq 'DE' and ID eq %d", session),
		"$select": "LegislativePeriodNumber",
	}, &rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 || rows[0].LegislativePeriodNumber <= 0 {
		return 0, fmt.Errorf("parlamentch: session %d has no legislative period", session)
	}
	if c.legislatures == nil {
		c.legislatures = map[int64]int64{}
	}
	c.legislatures[session] = rows[0].LegislativePeriodNumber
	return rows[0].LegislativePeriodNumber, nil
}

// srProtocolBase is where the Ständerat's protocols are read from.
func (c *Client) srProtocolBase() string {
	if c.srBase != "" {
		return c.srBase
	}
	return DefaultSRProtocolBase
}

// SetSRProtocolBase points the Ständerat protocol downloads at another host,
// for tests.
func (c *Client) SetSRProtocolBase(u string) { c.srBase = strings.TrimSuffix(u, "/") }

// readProtocol is the protocol at u, from the protocols read in this process
// where it is one of them. online is false while it is not published.
func (c *Client) readProtocol(u string) (res protocolResult, online bool, err error) {
	if r, ok := protocols.Load(u); ok {
		return r.(protocolResult), true, nil
	}
	data, status, err := c.download(u)
	if status == 404 {
		return protocolResult{}, false, nil
	}
	if err != nil {
		return protocolResult{}, true, err
	}
	p, perr := parseSRProtocol(data)
	res = protocolResult{p: p, err: perr}
	protocols.Store(u, res)
	return res, true, nil
}

// soleNumberedBill is the number of a business's one numbered bill, for a
// Ständerat vote whose protocol names none, or 0 where it has several. A
// business of one draft is served with a second, unnumbered bill as well,
// which carries the business's own decisions (22.405, 25.065).
func (c *Client) soleNumberedBill(id int64) (int64, error) {
	var bills []billDTO
	if err := c.get("/Bill", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "ID,BillNumber,BillType",
	}, &bills); err != nil {
		return 0, err
	}
	var n int64
	for _, b := range bills {
		if b.BillNumber > 0 {
			if n > 0 {
				return 0, nil
			}
			n = b.BillNumber
		}
	}
	return n, nil
}
