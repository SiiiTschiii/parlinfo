package votes

import (
	"errors"
	"strings"
)

// Omission marks text left out of a quote, as a newspaper marks it: where a
// sentence was dropped, and before or after a passage taken from a longer
// text.
const Omission = "[…]"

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
// member submitted, sentences from the government's press release, or the
// decision a motion asks the parliament to take. The
// card says which, and links to where it can be checked; a summary in our
// words would be the one text on the card that is not the parliament's, and
// could not be checked against it.
type Summary struct {
	// Kind says which question the card answers, and so its heading.
	Kind SummaryKind

	// Asked is the text the business was submitted with: what a motion,
	// postulate or initiative asks for. Empty for a bill, which the
	// government submits with a message rather than a demand.
	Asked string

	// Change is what a bill is about, quoted from the press release published
	// with it, from the report the government submits it with, or from the
	// decision the parliament is asked to take, every omission marked with
	// Omission. Empty for a business that only asks.
	Change string

	// Source names the text Change is quoted from, as the card prints it:
	// "Medienmitteilung des Bundesrates vom 13.03.2026", "Antrag des
	// Regierungsrates vom 8. Juli 2026", "Weisung des Stadtrats vom 18. März
	// 2026". Empty when Change is.
	Source string

	// Site is where the whole text can be read, as the card's footer names
	// it: "parlament.ch", "kantonsrat.zh.ch". The card quotes, so it always
	// says where the quote can be checked.
	Site string

	// ChangeRequested reports that a change to the text Asked quotes was
	// moved in a sitting before the vote. The card then says so beside the
	// quote, because the text voted on may not be the one quoted. It does
	// not say whether the change carried: the sources record that days after
	// the bot has posted.
	ChangeRequested bool
}

// SummaryKind is the question a summary answers.
type SummaryKind int

const (
	// SummaryMotion: what the motion asks for.
	SummaryMotion SummaryKind = iota + 1
	// SummaryPostulate: what the postulate asks for.
	SummaryPostulate
	// SummaryInitiative: what the parliamentary initiative asks for, at every
	// stage. The committee's press release on its draft law reports on the
	// committee's work more than on what the draft does, so the text the
	// initiative was filed with is the better answer at the final vote too.
	SummaryInitiative
	// SummaryCantonal: what the canton asks for, in a Standesinitiative.
	SummaryCantonal
	// SummaryBill: what the bill is about, from the government's press
	// release; for a Kantonsrat credit, from the decision moved; for a
	// Weisung to the Gemeinderat, from the Weisung.
	SummaryBill
)

// Validate reports why s cannot be shown, or nil. The card needs text for its
// kind, a source for any bill text it quotes and the site that has the whole
// text.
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
			return errors.New("a bill needs what it is about")
		}
	default:
		return errors.New("unknown summary kind")
	}
	if change != "" && strings.TrimSpace(s.Source) == "" {
		return errors.New("a quoted bill text needs its source")
	}
	if strings.TrimSpace(s.Site) == "" {
		return errors.New("a quote needs the site where it can be checked")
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
