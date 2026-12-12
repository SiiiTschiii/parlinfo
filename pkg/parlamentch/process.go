package parlamentch

import (
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The Nationalrat's process adapter: where a business stands after the vote a
// group reports, in parlament.ch's own words (see votes.Process).
//
// Each rule below covers one kind of vote whose next status the service
// records the same way every time. They were read off the Sommer- and
// Herbstsession 2026, every Nationalrat vote of the kind against the status
// its business got next:
//
//   - a motion adopted as first chamber: "In Kommission des Ständerats", 52 of 52
//   - a motion adopted as second chamber: "Überwiesen an den Bundesrat", 33 of 33
//   - a postulate adopted: "Überwiesen an den Bundesrat", 12 of 13
//   - a motion or postulate rejected: "Erledigt", 77 of 77
//   - an initiative given no leave ("Keine Folge gegeben"): "Erledigt", 15 of 15
//   - a Schlussabstimmung, adopted or rejected: "Erledigt", 15 of 15
//
// A Bundesrat's bill at its Gesamt- or Schlussabstimmung, and an initiative's
// bill at its Schlussabstimmung, get the bill's path through both chambers
// instead, as billPath draws it for either; the rules below for those votes
// hold for a group of Gesamtabstimmungen on several bills and for an
// initiative's Gesamtabstimmung.
//
// Three kinds of vote continue under more than one status: a motion adopted as
// amended (2 of its 3 went back to the Ständerat), an initiative given leave
// and a Gesamtabstimmung, after which a bill goes to the other chamber, into
// the Differenzbereinigung or to the Schlussabstimmung. They get the path up
// to the vote and no next step (votes.Process.Open). An adopted
// Gesamtabstimmung on a federal law or an ordinance of the Federal Assembly
// says instead that the Schlussabstimmung is still ahead. A law is never
// adopted without one (Parlamentsgesetz Art. 81), so at the vote it always is:
// of the 154 such votes in the legislature since December 2023, 125 were
// followed by one, and the rest are still before parliament or failed later in
// the other chamber. Bundesbeschlüsse do not get the line: the service types
// some it never holds a Schlussabstimmung on as Bundesbeschluss rather than
// Einfacher Bundesbeschluss (the Rüstungsprogramm 2025, two credits of
// 24.017).
//
// A Gesamtabstimmung on a bill of the Bundesrat's that the Ständerat has not
// decided on yet names the Ständerat as the next step, adopted or rejected
// alike: a bill needs both chambers, and a rejection counts as Nichteintreten,
// which the other chamber decides on too (Parlamentsgesetz Art. 74 Abs. 5,
// Art. 95). Of the 838 Nationalrat Gesamtabstimmungen from December 2019 to
// December 2026, 440 were on a bill the Ständerat had not decided on: 413
// were followed by the Ständerat and 23 still wait for it. One was filed on a
// bill whose debate had not begun (22.041, vote 29454). The other four were
// Parlamentarische Initiativen on the Nationalrat's own rules and committees,
// which it decides alone, and which the service tells apart from no other
// bill; so initiatives keep the open end. The line takes the place of the
// Schlussabstimmung's, since the Ständerat's turn comes first.
//
// Everything else gets no process: a business with several bills, a group
// whose outcome the meanings do not settle, and any business type not named
// here.
//
// The rules read the service's codes — the business type, the council, the
// decision — which are the same in every language's feed, and the history is
// read from the feed of the post's language. So a French or Italian post gets
// the process the German one does, in the words parlament.ch uses in that
// language; the few the adapter states itself are in processWords.

var _ votes.ProcessSource = (*Client)(nil)

// typeFederalCouncil is the service's name for a bill the Bundesrat put
// before parliament.
const typeFederalCouncil = "Geschäft des Bundesrates"

// businessKinds are the types the rules below know, by the service's
// BusinessType code, under their German names: the code is the same in every
// language's feed, where the name is not ("Objet du Conseil fédéral",
// "Mozione").
var businessKinds = map[int]string{1: typeFederalCouncil, 3: typeStandesIv, 4: typeParlIv, 5: typeMotion, 6: typePostulat}

// The service's codes the rules read, the same in every language's feed: the
// councils (Council) and the decisions they record (ResolutionId).
const (
	councilNational = 1
	councilStates   = 2

	resolutionAdopted  = 20
	resolutionRejected = 22
	resolutionLeave    = 16
	resolutionNoLeave  = 51
)

// amended matches a meaning that adopts a motion as amended, which sends it
// back to the other chamber rather than on to the Bundesrat.
var amended = regexp.MustCompile(`(?i)modifi|geändert|änderung`)

type processBusinessDTO struct {
	SubmissionCouncil          int    `json:"SubmissionCouncil"`
	FederalCouncilProposalText string `json:"FederalCouncilProposalText"`
	FederalCouncilProposalDate string `json:"FederalCouncilProposalDate"`
	SubmissionDate             string `json:"SubmissionDate"`
}

type billDTO struct {
	ID         string `json:"ID"`
	BillNumber int64  `json:"BillNumber"`
	BillType   int    `json:"BillType"`
}

type resolutionDTO struct {
	ResolutionDate         string `json:"ResolutionDate"`
	ResolutionID           int    `json:"ResolutionId"`
	Council                int    `json:"Council"`
	ResolutionText         string `json:"ResolutionText"`
	CouncilName            string `json:"CouncilName"`
	CommitteeName          string `json:"CommitteeName"`
	CommitteeAbbreviation1 string `json:"CommitteeAbbreviation1"`
}

type preconsultationDTO struct {
	CommitteeName string `json:"CommitteeName"`
	Abbreviation1 string `json:"Abbreviation1"`
}

// Process implements votes.ProcessSource.
func (c *Client) Process(group []votes.Vote) (*votes.Process, error) {
	// Without the vote's date there is no telling which decisions came before
	// it.
	if len(group) == 0 || group[0].DateString() == "" {
		return nil, none("Abstimmung ohne Datum")
	}
	id, err := strconv.ParseInt(group[0].Affair.ID, 10, 64)
	if err != nil {
		return nil, none("Geschäftsnummer nicht lesbar")
	}
	// A vote the chamber repeated says nothing any more; the repetition does.
	group = c.standing(group)
	p, err := c.process(id, group)
	if errors.Is(err, errSeveralBills) {
		return nil, none("mehrere Entwürfe, und die Abstimmung nennt keinen")
	}
	if p != nil {
		p.About = typeAbout[c.language()][c.businessKind(group[0])]
		// A group on several bills is about none of them in particular.
		if n, bill := c.billCounts[id], c.labels[group[0].SourceID].billNumber; n > 1 && bill > 0 && oneBill(c, group) {
			p.Bill = fmt.Sprintf(c.processWords().bill, bill, n)
		}
	}
	return p, err
}

// typeAbout is parlament.ch's own sentence on what each business type asks
// for, the first of its page on the type ("Parlamentsporträt",
// "Beratungsgegenstände und parlamentarische Verfahren"), read 09.11.2026.
// The French and Italian are the first sentence of each type's section on
// the page's French and Italian versions ("Initiatives parlementaires,
// initiatives déposées par des cantons et interventions"; "Iniziative
// parlamentari, iniziative cantonali e interventi parlamentari"), read
// 09.11.2026.
var typeAbout = map[votes.Language]map[string]string{
	votes.German: {
		typeMotion:    "Mit einer Motion wird der Bundesrat beauftragt, einen Entwurf zu einem Erlass der Bundesversammlung vorzulegen oder eine Massnahme zu treffen.",
		typePostulat:  "Ein Postulat beauftragt den Bundesrat zu prüfen und zu berichten, ob ein Entwurf zu einem Erlass der Bundesversammlung vorgelegt oder eine Massnahme getroffen werden muss.",
		typeParlIv:    "Mit einer parlamentarischen Initiative kann ein Ratsmitglied, eine Fraktion oder eine Kommission den Entwurf zu einem Erlass oder die Grundzüge eines solchen Erlasses vorschlagen.",
		typeStandesIv: "Jeder Kanton kann mit einer Standesinitiative vorschlagen, dass eine Kommission einen Entwurf für einen Erlass der Bundesversammlung ausarbeitet.",
	},
	votes.French: {
		typeMotion:    "La motion charge le Conseil fédéral de déposer un projet d’acte de l’Assemblée fédérale ou de prendre une mesure.",
		typePostulat:  "Le postulat charge le Conseil fédéral d’examiner l’opportunité, soit de déposer un projet d’acte de l’Assemblée fédérale, soit de prendre une mesure et de présenter un rapport à ce sujet.",
		typeParlIv:    "Par la voie d’une initiative, un député, un groupe parlementaire ou une commission peut proposer qu’une commission élabore un projet d’acte de l’Assemblée fédérale.",
		typeStandesIv: "Tout canton peut proposer, au moyen d’une initiative, qu’une commission élabore un projet d’acte de l’Assemblée fédérale.",
	},
	votes.Italian: {
		typeMotion:    "La mozione incarica il Consiglio federale di presentare un disegno di atto legislativo dell’Assemblea federale o di prendere un provvedimento.",                                                  //nolint:misspell // Italian, as parlament.ch words it
		typePostulat:  "Il postulato incarica il Consiglio federale di esaminare l’opportunità di proporre un disegno di atto legislativo dell’Assemblea federale o di prendere un provvedimento.",                       //nolint:misspell // Italian, as parlament.ch words it
		typeParlIv:    "Mediante un’iniziativa parlamentare un parlamentare, un gruppo o una commissione parlamentare può proporre che una commissione elabori un progetto di atto legislativo dell’Assemblea federale.", //nolint:misspell // Italian, as parlament.ch words it
		typeStandesIv: "Ogni Cantone può proporre mediante un’iniziativa che una commissione elabori un progetto di atto legislativo dell'Assemblea federale.",                                                           //nolint:misspell // Italian, as parlament.ch words it
	},
}

// businessKind is the German name of a vote's business type, read from its
// type code where that was fetched and otherwise from the name the vote
// carries, which is the German one in the German feed.
func (c *Client) businessKind(v votes.Vote) string {
	if id, err := strconv.ParseInt(v.Affair.ID, 10, 64); err == nil {
		if code, ok := c.businessCodes[id]; ok {
			if kind, ok := businessKinds[code]; ok {
				return kind
			}
		}
	}
	return v.Affair.Type
}

func none(reason string) error { return votes.NoProcess{Reason: reason} }

// oneBill reports whether every vote of a group is on the same bill.
func oneBill(c *Client, group []votes.Vote) bool {
	for _, v := range group[1:] {
		if c.labels[v.SourceID].billNumber != c.labels[group[0].SourceID].billNumber {
			return false
		}
	}
	return true
}

// errSeveralBills stops a business with more than one bill when the vote does
// not say which it was on. Such a business — a Volksinitiative and its
// counter-proposal, a law and its decree — has a history for each, and a card
// that merged them listed one bill's rejection on the way to the other's
// adoption: the service files decisions by bill, not by business. So the
// history is read from the vote's own bill, and without it there is none.
var errSeveralBills = errors.New("business has several bills, and the vote names none")

func (c *Client) process(id int64, group []votes.Vote) (*votes.Process, error) {
	if l := c.labels[group[0].SourceID]; len(group) == 1 && group[0].Outcome == "" && c.filedKind(group[0]) != "" && l.meaningYes == "" && l.meaningNo == "" {
		v, err := c.recordedOutcome(id, group[0])
		if err != nil {
			return nil, err
		}
		group = []votes.Vote{v}
	}
	w := c.processWords()
	switch t := c.businessKind(group[0]); t {
	case typeMotion, typePostulat:
		v, why := c.decisiveFiledVote(group)
		if why == whyAmended {
			// Back to the other chamber or on to the Bundesrat: the path is
			// shown, the next step is not.
			return c.openProcess(id, v, votes.ProcessStep{Label: w.council, Detail: w.amended, State: votes.StepCurrent, Verdict: votes.VerdictAdopted}, false, false)
		}
		if why != "" {
			return nil, none(why)
		}
		return c.filedProcess(id, t, v)
	case typeParlIv, typeStandesIv:
		v, why := c.decisiveFiledVote(group)
		if why == "" {
			switch v.Outcome {
			case outcomeNoLeave:
				return c.closingProcess(id, v, votes.ProcessStep{
					Label: w.council, Detail: w.noLeave, State: votes.StepEnded})
			case outcomeLeave:
				// "Vorprüfung - in Kommission des Ständerates" or "In
				// Kommission des Ständerats": the path is shown, the next
				// step is not.
				return c.openProcess(id, v, votes.ProcessStep{Label: w.council, Detail: w.leave, State: votes.StepCurrent, Verdict: votes.VerdictAdopted}, false, false)
			}
		}
		// A vote on leave whose meaning cannot be read says so, rather than
		// being reported as no Schlussabstimmung, which it never claimed to be.
		if len(group) == 1 && !isFinalVote(group[0].Subtitle) && strings.TrimSpace(group[0].Subtitle) == "" && why != "" {
			return nil, none(why)
		}
		return c.finalVoteProcess(id, group)
	case typeFederalCouncil:
		return c.finalVoteProcess(id, group)
	case "":
		return nil, none("Geschäftsart unbekannt")
	default:
		return nil, none("Geschäftsart " + t + ": keine Regel")
	}
}

// decisiveFiledVote is the one vote of a group whose outcome the meanings
// state, or the reason there is none: not exactly one such vote, or one that
// adopts the business as amended.
func (c *Client) decisiveFiledVote(group []votes.Vote) (votes.Vote, string) {
	var decisive []votes.Vote
	for _, v := range group {
		if v.Outcome != "" {
			decisive = append(decisive, v)
		}
	}
	switch len(decisive) {
	case 0:
		return votes.Vote{}, "keine Abstimmung, deren Ausgang die Quelle nennt (z. B. über einzelne Punkte, Abschreibung oder Fristverlängerung)"
	case 1:
	default:
		return votes.Vote{}, fmt.Sprintf("%d Abstimmungen mit Ausgang am selben Tag: welche entscheidet, ist nicht eindeutig", len(decisive))
	}
	v := decisive[0]
	l := c.labels[v.SourceID]
	if !amended.MatchString(l.meaningYes) && !amended.MatchString(l.meaningNo) {
		return v, ""
	}
	// The card says "Annahme mit Änderung", so the meaning that won must say
	// the motion was adopted as amended: Ja's where Ja carried the vote,
	// Nein's where Nein did. A mention on the losing side, or "ohne
	// Änderung", is not that.
	won := l.meaningNo
	if v.Decision == outcomeAdopted {
		won = l.meaningYes
	}
	if v.Outcome == outcomeAdopted && (v.Decision == outcomeAdopted || v.Decision == outcomeFailed) &&
		amended.MatchString(won) && !unamended.MatchString(won) {
		return v, whyAmended
	}
	return votes.Vote{}, "Abstimmung, deren Antrag eine Änderung nennt, ohne dass die gewonnene Bedeutung die Annahme mit Änderung ist: keine Regel"
}

// unamended matches a meaning that adopts a motion unchanged while naming a
// change, which amended alone would read as an amendment.
var unamended = regexp.MustCompile(`(?i)ohne\s+änderung|sans\s+modification|senza\s+modific|non\s+modifi`)

// whyAmended is decisiveFiledVote's answer for a business adopted as amended,
// which goes back to the other chamber or on to the Bundesrat. The vote comes
// with it.
const whyAmended = "Annahme mit Änderung: geht zurück an den anderen Rat oder an den Bundesrat, nächster Status nicht eindeutig"

// filedProcess is the process of a motion or postulate after the Nationalrat
// decided it.
func (c *Client) filedProcess(id int64, businessType string, v votes.Vote) (*votes.Process, error) {
	w := c.processWords()
	if v.Outcome == outcomeFailed {
		return c.closingProcess(id, v, votes.ProcessStep{Label: w.council, Detail: w.rejected, State: votes.StepEnded})
	}
	if v.Outcome != outcomeAdopted {
		return nil, none("Ausgang " + v.Outcome + ": keine Regel")
	}
	steps, b, otherChamber, err := c.history(id, v)
	if err != nil {
		return nil, err
	}
	steps = votes.TrimHistory(steps, votes.MaxProcessSteps-2)
	steps = append(steps, votes.ProcessStep{Label: w.council, Detail: dated(v.DateString(), w.adopted), State: votes.StepCurrent, Verdict: votes.VerdictAdopted})

	if businessType == typePostulat || otherChamber {
		steps = append(steps, votes.ProcessStep{Label: w.transmitted, State: votes.StepNext})
		return &votes.Process{Steps: steps, Next: w.transmitted}, nil
	}
	// A motion the Nationalrat adopts first goes to the Ständerat. One filed
	// in the Ständerat that reaches the Nationalrat first fits neither rule.
	if b.SubmissionCouncil != 1 {
		return nil, none("im Ständerat eingereichte Motion, über die der Ständerat noch nicht entschieden hat")
	}
	next := votes.ProcessStep{Label: w.inCommittee, State: votes.StepNext}
	text := w.inCommittee
	if name, abbr, err := c.standeratCommittee(id); err != nil {
		return nil, err
	} else if name != "" {
		next.Detail = name
		if abbr != "" {
			next.Detail += " (" + abbr + ")"
			text += " (" + abbr + ")"
		}
	}
	steps = append(steps, next)
	return &votes.Process{Steps: steps, Next: text}, nil
}

// adoptsBill reports whether a vote's Ja adopts its bill: one of the
// plainMeanings, or one followed by a note on what the bill says, as a
// Volksinitiative's decree carries it — "Annahme der Vorlage (Empfehlung auf
// Ablehnung der Volksinitiative)", and the same in French on 25.059. Ja adopts
// the decree either way; the note is its content. "Antrag der Mehrheit
// (Annahme der Vorlage)" is not: its Ja is a motion's.
func adoptsBill(meaningYes string) bool {
	m := strings.ToLower(strings.TrimSpace(meaningYes))
	if plainMeanings[m] {
		return true
	}
	head, _, ok := strings.Cut(m, " (")
	return ok && strings.HasSuffix(m, ")") && plainMeanings[head]
}

// finalVoteProcess is the process of a business whose group is a vote on a
// whole bill. After its Schlussabstimmung, the last vote it takes, it is
// "Erledigt" whichever way the vote went. After a Gesamtabstimmung it goes on
// under a status that is not certain, so the process ends at the vote; see the
// rules at the top. The group must be that one vote, with Ja meaning to adopt
// the bill, so the verdict says what the vote did.
func (c *Client) finalVoteProcess(id int64, group []votes.Vote) (*votes.Process, error) {
	if len(group) > 1 {
		return c.overallGroupProcess(id, group)
	}
	if len(group) != 1 {
		return nil, none(fmt.Sprintf("%d Abstimmungen am selben Tag (z. B. Detailberatung, Gesamtabstimmung): nur eine Schluss- oder Gesamtabstimmung allein hat eine Regel", len(group)))
	}
	v := group[0]
	final, overall := isFinalVote(v.Subtitle), isOverallVote(v.Subtitle)
	if !final && !overall {
		return nil, none("weder Schluss- noch Gesamtabstimmung (" + strings.TrimSpace(v.Subtitle) + "): nächster Status nicht eindeutig")
	}
	if !adoptsBill(c.labels[v.SourceID].meaningYes) {
		return nil, none("Ja bedeutet nicht \"Annahme des Entwurfs\" (" + c.labels[v.SourceID].meaningYes + ")")
	}
	if v.Decision != outcomeAdopted && v.Decision != outcomeFailed {
		return nil, none("kein Ausgang (Stimmengleichheit)")
	}
	w := c.processWords()
	adopted := v.Decision == outcomeAdopted
	// A bill's card follows its path through both chambers (see billPath):
	// a Bundesrat's bill at either vote, an initiative's at its
	// Schlussabstimmung. An initiative's Gesamtabstimmung keeps the rules
	// below, since some bills on the Nationalrat's own rules it decides alone.
	if kind := c.businessKind(v); kind == typeFederalCouncil || final {
		return c.billPath(id, pathVote{
			council: councilNational, final: final, adopted: adopted, at: v.Date,
			yes: deint(v.Yes), no: deint(v.No), billNumber: c.labels[v.SourceID].billNumber,
			fromFederalCouncil: kind == typeFederalCouncil,
		})
	}
	var p *votes.Process
	var err error
	switch {
	case final && adopted:
		p, err = c.closingProcess(id, v, votes.ProcessStep{Label: w.council, Detail: w.finalAdopted, State: votes.StepCompleted})
	case final:
		p, err = c.closingProcess(id, v, votes.ProcessStep{Label: w.council, Detail: w.finalRejected, State: votes.StepEnded})
	default:
		detail, verdict := w.overallRejected, votes.VerdictRejected
		if adopted {
			detail, verdict = w.overallAdopted, votes.VerdictAdopted
		}
		// Only a law and an ordinance are certain to see a
		// Schlussabstimmung; and only while adopted, since a rejection
		// counts as Nichteintreten and can end the bill without one.
		var pending bool
		if adopted {
			bill, berr := c.billOf(id, c.labels[v.SourceID].billNumber)
			if berr != nil {
				return nil, berr
			}
			pending = bill.BillType == billTypeLaw || bill.BillType == billTypeOrdinance
		}
		toStates := c.businessKind(v) == typeFederalCouncil
		p, err = c.openProcess(id, v, votes.ProcessStep{Label: w.council, Detail: detail, State: votes.StepCurrent, Verdict: verdict}, pending, toStates)
	}
	if p != nil {
		p.VoteAbout = w.finalAbout
		if overall {
			p.VoteAbout = w.overallAbout
		}
	}
	return p, err
}

// overallGroupProcess is the process of a business whose group is its
// Gesamtabstimmungen on several of its bills, one each: the Voranschlag's
// Bundesbeschlüsse on one afternoon, a law and its credit. The service keeps a
// history per bill, so the card shows one only where every bill's is the
// same, and this vote's step names the votes rather than a verdict, which
// differs from bill to bill and stands on the result cards. The line that the
// Schlussabstimmung is still ahead holds only where it holds for every bill.
func (c *Client) overallGroupProcess(id int64, group []votes.Vote) (*votes.Process, error) {
	seen := map[int64]bool{}
	pending := true
	for _, v := range group {
		if !isOverallVote(v.Subtitle) {
			return nil, none(fmt.Sprintf("%d Abstimmungen am selben Tag, nicht alle Gesamtabstimmungen: nur eine Schluss- oder Gesamtabstimmung allein hat eine Regel", len(group)))
		}
		n := c.labels[v.SourceID].billNumber
		if n <= 0 || seen[n] {
			return nil, none("mehrere Gesamtabstimmungen, nicht je eine über einen genannten Entwurf")
		}
		seen[n] = true
		bill, err := c.billOf(id, n)
		if err != nil {
			return nil, err
		}
		if !adoptsBill(c.labels[v.SourceID].meaningYes) || v.Decision != outcomeAdopted ||
			(bill.BillType != billTypeLaw && bill.BillType != billTypeOrdinance) {
			pending = false
		}
	}

	var steps []votes.ProcessStep
	toStates := c.businessKind(group[0]) == typeFederalCouncil
	for i, v := range group {
		h, _, otherChamber, err := c.history(id, v)
		if err != nil {
			return nil, err
		}
		toStates = toStates && !otherChamber
		if i > 0 && !(&votes.Process{Steps: h}).Equal(&votes.Process{Steps: steps}) {
			return nil, none("Entwürfe mit verschiedenem Verlauf: kein gemeinsamer Prozess")
		}
		steps = h
	}
	w := c.processWords()
	step := votes.ProcessStep{
		Label:  w.council,
		Detail: dated(group[0].DateString(), fmt.Sprintf(w.overallVotes, len(group))),
		State:  votes.StepCurrent,
	}
	// The last vote of the group is the one a status after it follows. A
	// closing status marks the step adopted where every bill was, rejected
	// where every bill was, and is not shown where they went both ways.
	last := group[0]
	adopted, rejected := true, true
	for _, v := range group {
		if v.Date.After(last.Date) {
			last = v
		}
		plain := adoptsBill(c.labels[v.SourceID].meaningYes)
		adopted = adopted && plain && v.Decision == outcomeAdopted
		rejected = rejected && plain && v.Decision == outcomeFailed
	}
	// The step's own mark follows the same rule: a tick where every bill was
	// adopted, a cross where every one was rejected, and neither where they
	// went both ways (26.041 on 3 December 2026, two of four rejected).
	switch {
	case adopted:
		last.Decision = outcomeAdopted
		step.Verdict = votes.VerdictAdopted
	case rejected:
		last.Decision = outcomeFailed
		step.Verdict = votes.VerdictRejected
	default:
		last.Decision = ""
	}
	p := c.withRecordedNext(id, last, steps, step, pending, toStates)
	p.VoteAbout = w.overallAbout
	return p, nil
}

var _ votes.BillProcessSource = (*Client)(nil)

// BillProcesses implements votes.BillProcessSource, for a group whose votes
// are each the Schluss- or Gesamtabstimmung on a different bill, named, of one
// business: 25.059, a Volksinitiative's decree and the counter-proposal's law,
// went through different steps before their Schlussabstimmungen; 26.051's
// Gesamtabstimmungen adopted one bill and rejected another. Each vote gets the
// process a vote on its bill alone gets, so each card shows the path its own
// bill took. A vote that names no bill gets none, as it would alone: 25.059's
// third Schlussabstimmung, 38971, names none. Any other group gets none at
// all: votes on details, or two on one bill, have no one bill each to follow.
func (c *Client) BillProcesses(group []votes.Vote) ([]*votes.Process, error) {
	seen := map[int64]bool{}
	for _, v := range group {
		// A vote a repetition replaced says nothing any more; its bill is
		// the repetition's.
		if c.labels[v.SourceID].repeated {
			continue
		}
		if !isFinalVote(v.Subtitle) && !isOverallVote(v.Subtitle) {
			return nil, none("nicht jede Abstimmung eine Schluss- oder Gesamtabstimmung: kein Prozess je Entwurf")
		}
		n := c.labels[v.SourceID].billNumber
		if n > 0 && seen[n] {
			return nil, none("zwei Abstimmungen über denselben Entwurf: kein Prozess je Entwurf")
		}
		seen[n] = true
	}
	out := make([]*votes.Process, len(group))
	for i, v := range group {
		if l := c.labels[v.SourceID]; l.billNumber <= 0 || l.repeated {
			continue
		}
		p, err := c.Process([]votes.Vote{v})
		var no votes.NoProcess
		if errors.As(err, &no) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = p
	}
	return out, nil
}

// The service's BillType codes for the bills whose adoption takes a
// Schlussabstimmung without exception in its data: Bundesgesetz and
// Verordnung (der Bundesversammlung).
const (
	billTypeLaw       = 6
	billTypeOrdinance = 7
)

// openProcess is the process of a business this vote moved on without its next
// status being certain: the history and the vote's step, and nothing after
// it, or, where pending, the line that the Schlussabstimmung is still ahead.
// Where toStates and the Ständerat has not decided on the bill yet, the next
// step is the Ständerat instead.
func (c *Client) openProcess(id int64, v votes.Vote, step votes.ProcessStep, pending, toStates bool) (*votes.Process, error) {
	steps, _, otherChamber, err := c.history(id, v)
	if err != nil {
		return nil, err
	}
	step.Detail = dated(v.DateString(), step.Detail)
	return c.withRecordedNext(id, v, steps, step, pending, toStates && !otherChamber), nil
}

// withRecordedNext ends an open process at this vote's step, or at the status
// the service has recorded since the vote, where it has.
//
// After the votes the rules cannot follow, parlament.ch records where the
// business went, usually within hours: "Geplant für die Schlussabstimmung"
// six hours after a Gesamtabstimmung, "Überwiesen an den Bundesrat" sixteen
// minutes after a motion adopted as amended, "Erledigt" the same morning
// after a Gesamtabstimmung that closed an Einfacher Bundesbeschluss. A post
// that goes out first has none of it and ends at the vote; a card drawn
// later, as the LinkedIn digest draws them, names the step. The first status
// timed after the vote is the one it led to. A source that cannot be reached
// leaves the process open rather than holding it back.
//
// Without a recorded status, toStates names the Ständerat as the next step,
// which a Gesamtabstimmung as first chamber leads to (see the rules at the
// top), and pending the Schlussabstimmung still ahead.
func (c *Client) withRecordedNext(id int64, v votes.Vote, steps []votes.ProcessStep, step votes.ProcessStep, pending, toStates bool) *votes.Process {
	w := c.processWords()
	// A closed business marks this vote's step adopted or rejected, which
	// needs one verdict; without one the card stays open.
	if s, ok := c.statusAfter(id, v.Date, c.nextDecisionDay(id, v)); ok && (s.BusinessStatusID != statusDone || v.Decision == outcomeAdopted || v.Decision == outcomeFailed) {
		if s.BusinessStatusID == statusDone {
			step.State = votes.StepEnded
			if v.Decision == outcomeAdopted {
				step.State = votes.StepCompleted
			}
			steps = votes.TrimHistory(steps, votes.MaxProcessSteps-1)
			return &votes.Process{Steps: append(steps, step), Next: strings.TrimSpace(s.BusinessStatusName), StatusLabel: w.statusHeading}
		}
		steps = votes.TrimHistory(steps, votes.MaxProcessSteps-2)
		name := strings.TrimSpace(s.BusinessStatusName)
		return &votes.Process{Steps: append(steps, step, votes.ProcessStep{Label: name, State: votes.StepNext}), Next: name}
	}
	if toStates {
		steps = votes.TrimHistory(steps, votes.MaxProcessSteps-2)
		return &votes.Process{Steps: append(steps, step, votes.ProcessStep{Label: w.standerat, State: votes.StepNext}), Next: w.standerat}
	}
	steps = votes.TrimHistory(steps, votes.MaxProcessSteps-1)
	p := &votes.Process{Steps: append(steps, step)}
	if pending {
		p.StatusLabel, p.Next = w.pendingHeading, w.pendingFinal
	}
	return p
}

// statusDone is the service's BusinessStatusId for "Erledigt".
const statusDone = 229

type businessStatusDTO struct {
	BusinessStatusID   int    `json:"BusinessStatusId"`
	BusinessStatusName string `json:"BusinessStatusName"`
	BusinessStatusDate string `json:"BusinessStatusDate"`
}

// nextDecisionDay is the day of the first decision on v's bill after v's day,
// by either council or a committee, as "2006-01-02", or "" where the service
// has recorded none yet or cannot be read.
func (c *Client) nextDecisionDay(id int64, v votes.Vote) string {
	bill, err := c.billOf(id, c.labels[v.SourceID].billNumber)
	if err != nil {
		return ""
	}
	rs, err := c.resolutions(bill)
	if err != nil {
		return ""
	}
	day := v.DateString()
	for _, r := range rs {
		if d := odataDay(r.ResolutionDate); d > day {
			return d
		}
	}
	return ""
}

// statusAfter is the first status the service recorded for the business
// after at, and false where it has recorded none yet or cannot be read.
//
// A status counts only before the bill's next decision, the day until: a card
// drawn after the Ständerat and the Schlussabstimmung have followed finds
// "Erledigt" as the first status after a Gesamtabstimmung where nothing was
// recorded between, and that closure is the later vote's, not this one's.
func (c *Client) statusAfter(id int64, at time.Time, until string) (businessStatusDTO, bool) {
	if at.IsZero() {
		return businessStatusDTO{}, false
	}
	var ss []businessStatusDTO
	if err := c.get("/BusinessStatus", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "BusinessStatusId,BusinessStatusName,BusinessStatusDate",
	}, &ss); err != nil {
		log.Printf("⚠️  parlamentch: no status history for %d, the card ends at the vote: %v", id, err)
		return businessStatusDTO{}, false
	}
	var first businessStatusDTO
	var firstAt time.Time
	for _, s := range ss {
		// Unlike VoteEnd (see parseODataDate), a status's date is a true
		// instant: "Überwiesen an den Bundesrat" on 24.09.2026 reads 07:31
		// UTC, sixteen minutes after a vote stamped 09:15 Zürich time.
		t := odataInstant(s.BusinessStatusDate)
		if until != "" && t.In(zurich).Format("2006-01-02") >= until {
			continue
		}
		if t.After(at) && strings.TrimSpace(s.BusinessStatusName) != "" && (firstAt.IsZero() || t.Before(firstAt)) {
			first, firstAt = s, t
		}
	}
	return first, !firstAt.IsZero()
}

// isFinalVote reports whether a vote's subtitle names a Schlussabstimmung, in
// either language the service has used, or as the Italian post labels it (see
// subjectLabels).
func isFinalVote(subtitle string) bool {
	s := strings.ToLower(strings.TrimSpace(subtitle))
	return strings.HasPrefix(s, "vote final") || strings.HasPrefix(s, "schlussabstimmung") || strings.HasPrefix(s, "votazione finale")
}

// isOverallVote reports whether a vote's subtitle names a Gesamtabstimmung, in
// the same languages as isFinalVote. "Gesamtabstimmung zur Vorlage 2" is one.
func isOverallVote(subtitle string) bool {
	s := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(subtitle)), "’", "'")
	return strings.HasPrefix(s, "vote sur l'ensemble") || strings.HasPrefix(s, "gesamtabstimmung") || strings.HasPrefix(s, "votazione sul complesso")
}

// closingProcess is a process this vote ends: the history, the vote's own
// step, and "Erledigt".
func (c *Client) closingProcess(id int64, v votes.Vote, step votes.ProcessStep) (*votes.Process, error) {
	steps, _, _, err := c.history(id, v)
	if err != nil {
		return nil, err
	}
	steps = votes.TrimHistory(steps, votes.MaxProcessSteps-1)
	step.Detail = dated(v.DateString(), step.Detail)
	w := c.processWords()
	return &votes.Process{Steps: append(steps, step), Next: w.done, StatusLabel: w.statusHeading}, nil
}

// history is the business's steps before the vote, as parlament.ch dates and
// words them.
//
// It opens with the filing, the "Einreichungsdatum" the business page heads
// every business with, and for a Vorstoss the Bundesrat's opinion, from the
// business's status history. Then every decision of either chamber on the vote's bill, in order: those of
// the days before, and those the other chamber took on the vote's own day,
// which the service dates but does not time. otherChamber reports whether the
// Ständerat decided it before.
func (c *Client) history(id int64, v votes.Vote) (steps []votes.ProcessStep, b processBusinessDTO, otherChamber bool, err error) {
	day := v.DateString()

	var bs []processBusinessDTO
	if err = c.get("/Business", query{
		"$filter": fmt.Sprintf("Language eq '%s' and ID eq %d", c.odataLanguage(), id),
		"$select": "SubmissionCouncil,FederalCouncilProposalText,FederalCouncilProposalDate,SubmissionDate",
	}, &bs); err != nil {
		return
	}
	if len(bs) == 0 {
		err = fmt.Errorf("business %d not found", id)
		return
	}
	b = bs[0]

	if d := odataDay(b.SubmissionDate); d != "" {
		steps = append(steps, votes.ProcessStep{Label: c.processWords().submitted, Detail: dayDE(d), State: votes.StepDone})
	}
	// The Bundesrat's proposal on a Vorstoss, dated, as the business page
	// prints it under "Antrag des Bundesrates". It is read off the business
	// itself: the status "Stellungnahme zum Vorstoss liegt vor", which this
	// used to date it by, is missing from businesses filed before 2022.
	if p, d := strings.TrimSpace(b.FederalCouncilProposalText), odataDay(b.FederalCouncilProposalDate); p != "" && d != "" && d < day {
		steps = append(steps, votes.ProcessStep{Label: c.processWords().proposal, Detail: dated(d, p), State: votes.StepDone})
	}

	bill, err := c.billOf(id, c.labels[v.SourceID].billNumber)
	if err != nil {
		return
	}
	resolutions, err := c.resolutions(bill)
	if err != nil {
		return
	}
	for _, r := range resolutions {
		council := strings.TrimSpace(r.CouncilName)
		d := odataDay(r.ResolutionDate)
		// The Nationalrat's own decisions of the day are this vote's, which
		// the adapter states itself.
		if d > day || (d == day && r.Council == councilNational) {
			continue
		}
		// A committee's decision carries no council but the committee: on an
		// initiative, "Folge geben (Erstrat)" and the other committee's
		// "Zustimmung" are the steps before the chamber votes, as the
		// business page's chronology lists them (20.454). It is labelled by
		// the committee's abbreviation, since its full name ("Kommission für
		// Wissenschaft, Bildung und Kultur Nationalrat") does not fit a
		// step's line. A decision with neither — "Abgeschrieben, weil nicht
		// innert zwei Jahren …", "Zurückgezogen", "Diskussion" — is the
		// service's bookkeeping, not a step.
		label := council
		if label == "" {
			abbr := strings.TrimSpace(r.CommitteeAbbreviation1)
			if abbr == "" || strings.TrimSpace(r.CommitteeName) == "" {
				continue
			}
			label = c.processWords().committee + " " + abbr
		}
		steps = append(steps, votes.ProcessStep{Label: label, Detail: dated(d, strings.TrimSpace(r.ResolutionText)), State: votes.StepDone})
		if r.Council == councilStates {
			otherChamber = true
		}
	}
	return
}

// dated prefixes a step's text with the day it was taken, as the business
// page prints it beside each decision.
func dated(day, text string) string {
	if day == "" {
		return text
	}
	if text == "" {
		return dayDE(day)
	}
	return dayDE(day) + " · " + text
}

// billOf is the bill a vote was on: the one numbered billNumber, or the
// business's only bill where the vote names none.
func (c *Client) billOf(id, billNumber int64) (billDTO, error) {
	var bills []billDTO
	if err := c.get("/Bill", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "ID,BillNumber,BillType",
	}, &bills); err != nil {
		return billDTO{}, err
	}
	numbered := 0
	for _, b := range bills {
		if b.BillNumber > 0 {
			numbered++
		}
	}
	if c.billCounts == nil {
		c.billCounts = map[int64]int{}
	}
	c.billCounts[id] = numbered
	for _, b := range bills {
		if billNumber > 0 && b.BillNumber == billNumber {
			return b, nil
		}
	}
	if billNumber == 0 && len(bills) == 1 {
		return bills[0], nil
	}
	return billDTO{}, errSeveralBills
}

// resolutions are the chambers' decisions on a bill, oldest first.
func (c *Client) resolutions(bl billDTO) ([]resolutionDTO, error) {
	var rs []resolutionDTO
	if err := c.get("/Resolution", query{
		"$filter": fmt.Sprintf("Language eq '%s' and IdBill eq guid'%s'", c.odataLanguage(), bl.ID),
	}, &rs); err != nil {
		return nil, err
	}
	sort.SliceStable(rs, func(i, j int) bool { return odataDay(rs[i].ResolutionDate) < odataDay(rs[j].ResolutionDate) })
	return rs, nil
}

// recordedOutcomes are the Nationalrat's decisions on filed business by the
// service's ResolutionId, and the outcome each stands for: "Annahme",
// "Ablehnung", "Folge gegeben" and "Keine Folge gegeben" in the German feed.
var recordedOutcomes = map[int]string{
	resolutionAdopted:  outcomeAdopted,
	resolutionRejected: outcomeFailed,
	resolutionLeave:    outcomeLeave,
	resolutionNoLeave:  outcomeNoLeave,
}

// recordedOutcome is v with the outcome the service records for the
// Nationalrat on the vote's day, for a vote on filed business whose meanings
// it does not serve: on 25.301 (28.04.2026) neither Ja nor Nein had one, and
// the decision "Keine Folge gegeben" was recorded the next morning. Until it
// is, or where the day holds anything but one such decision, v is returned
// as it is and gets no process.
func (c *Client) recordedOutcome(id int64, v votes.Vote) (votes.Vote, error) {
	bill, err := c.billOf(id, c.labels[v.SourceID].billNumber)
	if errors.Is(err, errSeveralBills) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	rs, err := c.resolutions(bill)
	if err != nil {
		return v, err
	}
	var found []int
	for _, r := range rs {
		if r.Council == councilNational && odataDay(r.ResolutionDate) == v.DateString() {
			found = append(found, r.ResolutionID)
		}
	}
	if len(found) == 1 {
		v.Outcome = recordedOutcomes[found[0]]
	}
	return v, nil
}

// standeratCommittee is the Ständerat committee that will deliberate the
// business, as the service names it, or "" where it names none yet.
func (c *Client) standeratCommittee(id int64) (name, abbreviation string, err error) {
	var pcs []preconsultationDTO
	if err := c.get("/Preconsultation", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
	}, &pcs); err != nil {
		return "", "", err
	}
	for _, p := range pcs {
		if strings.HasSuffix(strings.TrimSpace(p.CommitteeName), c.processWords().standerat) {
			return strings.TrimSpace(p.CommitteeName), strings.TrimSpace(p.Abbreviation1), nil
		}
	}
	return "", "", nil
}

func deint(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// odataDay is an OData date as YYYY-MM-DD in Swiss time, or "" when there is
// none.
func odataDay(s string) string {
	t := parseODataDate(s)
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// dayDE turns YYYY-MM-DD into the DD.MM.YYYY the cards print.
func dayDE(day string) string {
	if len(day) != 10 {
		return day
	}
	return day[8:10] + "." + day[5:7] + "." + day[0:4]
}

// odataInstant reads an OData date as the instant it says, in UTC.
func odataInstant(s string) time.Time {
	inner, ok := strings.CutPrefix(s, "/Date(")
	if !ok {
		return time.Time{}
	}
	inner, _ = strings.CutSuffix(inner, ")/")
	if i := strings.IndexAny(inner[1:], "+-"); i >= 0 {
		inner = inner[:i+1]
	}
	ms, err := strconv.ParseInt(inner, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}
