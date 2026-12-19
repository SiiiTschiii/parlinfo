package parlamentch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// reSRFiledSubject is the Gegenstand of the vote that decides a motion, a
// postulate or an initiative in the Ständerat: "Abstimmung über die Motion",
// "… über das Postulat", "… über die pa. Iv.", "… über die Standesinitiative",
// sometimes followed by " / Vote sur la motion". Votes on part of a motion
// ("Abstimmung über Punkt 3 der Motion"), on Eintreten, on a deadline, and a
// joint vote on two motions do not match: they decide something else, or more
// than one business. Of the Ständerat's 195 votes on such business in 2026,
// 136 match.
//
// The Gegenstand is typed by hand in German or in French: on 14. and
// 16.12.2026 it read "Vote sur la motion" and "Vote sur le postulat" on 14
// protocols. No French one on an initiative has been seen; its wording here
// follows the German.
var reSRFiledSubject = regexp.MustCompile(`(?i)^(?:` +
	`abstimmung über (?:die|das) (?:motion|postulat|parlamentarische initiative|pa\.? ?iv\.?|kt\.? ?iv\.?|standesinitiative)` +
	`|vote sur (?:la motion|le postulat|l['’](?:initiative (?:parlementaire|cantonale)|iv\. ?(?:pa|ct)\.?))` +
	`)(?:[\s/]|$)`)

// reSROrderMotion is a vote on procedure, which French also calls a motion.
var reSROrderMotion = regexp.MustCompile(`(?i)^vote sur la motion d['’]ordre`)

// decidesFiled reports whether a vote with this Gegenstand decides a filed
// business whole.
func decidesFiled(subject string) bool {
	subject = strings.TrimSpace(subject)
	return reSRFiledSubject.MatchString(subject) && !reSROrderMotion.MatchString(subject)
}

// filedKind is the German type of a vote that decides a filed business, as
// the service states it, or "" for every other vote. The Gegenstand says the
// vote decides the business; the business's type code says which kind it is,
// in every language. A type that cannot be fetched fails the run, as it does
// for the Nationalrat: dropping the vote would lose it once it ages out.
func (s *Staenderat) filedKind(v votes.Vote, p *srProtocol) (string, error) {
	if !decidesFiled(p.Subject) {
		return "", nil
	}
	id, err := strconv.ParseInt(v.Affair.ID, 10, 64)
	if err != nil {
		return "", nil
	}
	s.c.businessType(id)
	code, ok := s.c.businessCodes[id]
	if !ok {
		return "", fmt.Errorf("parlamentch: Ständerat vote %s: the type of business %s is unknown, so it cannot be told whether to post it", v.SourceID, v.Affair.Number)
	}
	return filedKinds[code], nil
}

// applyFiled sets what the protocol of a vote on a filed business says on its
// vote. As for the Nationalrat, what the vote did to the business is its
// outcome, and what Ja stood for is printed below the title; where the
// meanings cannot be read there is no verdict, and the meaning is printed as
// the protocol gives it.
func (s *Staenderat) applyFiled(v *votes.Vote, p *srProtocol, kind string) error {
	if _, err := s.applyTally(v, p); err != nil {
		return err
	}
	l := s.c.language()
	v.Subtitle = ""
	// What the status card reads off the protocol (see Staenderat.Process).
	s.c.labels[v.SourceID] = voteLabel{billNumber: p.Bill, meaningYes: p.MeaningYes, meaningNo: p.MeaningNo}
	yes, no := srMeaningSide(p.MeaningYes, kind), srMeaningSide(p.MeaningNo, kind)
	v.Outcome = outcomeOfSides(kind, yes, no, v.Decision)
	if v.Outcome != "" {
		v.Question = yesLabels[l] + ": " + jaPhraseFor(l, kind, yes)
		return nil
	}
	v.Decision = ""
	if m := strings.TrimSpace(p.MeaningYes); m != "" {
		v.Question = yesLabels[l] + ": " + m
	}
	return nil
}

// srMeaningSide reads one of a Ständerat protocol's meanings: "Antrag des
// Motionärs (Annahme)", "Antrag des Bundesrates (Ablehnung)", "Antrag der
// Mehrheit (keine Folge geben)".
//
// It differs from meaningSide in one rule. A Nationalrat meaning names the
// business ("Annahme der Motion"), and one that does not is not read, so that
// a motion turned into a postulate is not read as adopted. The Ständerat's
// name who proposed and what, rarely the business: the Gegenstand has already
// said which business the vote decides. So a meaning is read unless it names
// the other kind of business.
func srMeaningSide(meaning, businessType string) side {
	s := strings.ToLower(strings.TrimSpace(meaning))
	if s == "" || reNotTheDecision.MatchString(s) {
		return sideUnknown
	}
	switch businessType {
	case typeParlIv, typeStandesIv:
		switch {
		case reAgainstLeave.MatchString(s):
			return sideAgainst
		case reForLeave.MatchString(s):
			return sideFor
		}
	case typeMotion, typePostulat:
		other := "postulat"
		if businessType == typePostulat {
			other = "motion"
		}
		if strings.Contains(s, other) {
			return sideUnknown
		}
		against, for_ := reAgainst.MatchString(s), reFor.MatchString(s)
		switch {
		case against && !for_:
			return sideAgainst
		case for_ && !against:
			return sideFor
		}
	}
	return sideUnknown
}
