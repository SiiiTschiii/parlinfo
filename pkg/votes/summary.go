package votes

import (
	"errors"
	"strings"
)

// Summary is what the business a vote was on asks for or changes, in the
// parliament's own words, for the carousel card that says so.
//
// It exists because a vote card names the business and its result, and the
// title alone is often too little to tell what was decided: "Verluste aus der
// Strombeschaffung an die Grundversorgungstarife anrechnen" says what a
// parliamentary initiative is about, not what it does. A member of the
// Nationalrat asked for exactly this — a card saying what the motion or the
// postulate asks for, or what the bill changes.
//
// Every text in it is the source's own, quoted, never a paraphrase: the text a
// member submitted, the government's or a committee's press release. The card
// says which, and links to where it can be checked; a summary in our words
// would be the one text on the card that is not the parliament's, and could
// not be checked against it.
type Summary struct {
	// Kind says which question the card answers, and so its heading.
	Kind SummaryKind

	// Asked is the text the business was submitted with: what a motion,
	// postulate or initiative asks for. Empty for a bill, which the
	// government submits with a message rather than a demand.
	Asked string

	// Change is what the bill or the drafted law changes, quoted from the
	// press release published with it. Empty for a business that only asks.
	Change string

	// Source names the press release Change is quoted from, as the card's
	// footer prints it: "Medienmitteilung des Bundesrates vom 13.03.2026".
	// Empty when Change is.
	Source string
}

// SummaryKind is the question a summary answers.
type SummaryKind int

const (
	// SummaryMotion: what the motion asks for.
	SummaryMotion SummaryKind = iota + 1
	// SummaryPostulate: what the postulate asks for.
	SummaryPostulate
	// SummaryInitiative: what the parliamentary initiative asks for, at the
	// stage where the chamber decides whether to pursue it.
	SummaryInitiative
	// SummaryCantonal: what the canton asks for, in a Standesinitiative.
	SummaryCantonal
	// SummaryBill: what the bill changes, from the government's press release.
	SummaryBill
	// SummaryImplemented: a parliamentary initiative a committee has turned
	// into a draft law, at the vote on that draft. Both what it asked for and
	// how the draft carries it out, because the draft is what was voted on and
	// it is rarely the demand word for word.
	SummaryImplemented
)

// Validate reports why s cannot be shown, or nil. The card needs text for its
// kind and a source for any press release it quotes.
func (s *Summary) Validate() error {
	if s == nil {
		return errors.New("no summary")
	}
	asked, change := strings.TrimSpace(s.Asked), strings.TrimSpace(s.Change)
	switch s.Kind {
	case SummaryMotion, SummaryPostulate, SummaryInitiative, SummaryCantonal:
		if asked == "" {
			return errors.New("a demand needs the text it was submitted with")
		}
	case SummaryBill:
		if change == "" {
			return errors.New("a bill needs what it changes")
		}
	case SummaryImplemented:
		if asked == "" || change == "" {
			return errors.New("an implemented initiative needs both what it asked for and what the draft changes")
		}
	default:
		return errors.New("unknown summary kind")
	}
	if change != "" && strings.TrimSpace(s.Source) == "" {
		return errors.New("a quoted press release needs its source")
	}
	return nil
}

// GroupSummary returns the summary a posting group shows, or nil. Its votes
// are on one business and share it; a group whose votes disagree, or whose
// summary does not validate, shows none.
func GroupSummary(group []Vote) *Summary {
	if len(group) == 0 || IsWahlgeschaeftGroup(group) {
		return nil
	}
	s := group[0].Affair.Summary
	if s.Validate() != nil {
		return nil
	}
	for _, v := range group[1:] {
		if v.Affair.Summary == nil || *v.Affair.Summary != *s {
			return nil
		}
	}
	return s
}

// SummarySource is implemented by a Source that can say what a group's
// business asks for or changes. For a business it has no text for it returns
// nil and no error; an error is a source it could not reach. Either way the
// group posts without the card — see voteposting.PrepareGroups.
type SummarySource interface {
	Summary(group []Vote) (*Summary, error)
}
