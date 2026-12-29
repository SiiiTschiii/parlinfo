package openparldata

import (
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// A Kantonsrat vote gets a verdict only where a source says what Ja supported.
//
// The decision OpenParlData serves means that the motion put to the vote
// carried, never which motion it was. The chamber often votes on a proposal to
// reject the business (170 to 1 on 14/2023), or not to enter into it (98 to 75
// on 6010), and the archive's own label does not help: "Minderheitsantrag 48a"
// carried 128 to 49 on Ja votes against 48a. So the decision and the label are
// never enough, and two things are: the voting's meaning_of_yes, which the
// canton has left empty so far, and the entry the parliament files in the
// business's history, "Zustimmung mit 170 JA, 1 NEIN, 0 ENTH. (Ablehnung PI)".

// question is what a source says about one vote: what Ja supported, and what
// the vote did to the business. outcome is empty where only the first is known.
type question struct {
	yes      string // "Ablehnung der Initiative"
	decision string // whether Ja carried: "Ja" or "Nein"
	outcome  string // votes.Vote.Outcome
}

const (
	outcomeAccepted   = "angenommen"
	outcomeRejected   = "abgelehnt"
	outcomeReferred   = "überwiesen"
	outcomeNotEntered = "nicht eingetreten"
)

// reEntry reads a history entry that states one vote's counts. The groups are
// what was decided, the initiative it names (VI, PI, EI), the two counts with
// their labels, the abstentions, and the qualifier in brackets.
var reEntry = regexp.MustCompile(`^(Zustimmung|Ablehnung|Überweisung an Regierungsrat)(?: (VI|PI|EI))?(?: mit)? ` +
	`(\d+) (JA|NEIN), (\d+) (JA|NEIN), (\d+) ENTH\.?(?: \(([^)]+)\))?$`)

// reCounterProposal is the one entry that puts the counts in the brackets:
// "Zustimmung (Gegenvorschlag mit 105 JA, 71 NEIN, 0 ENTH." — unclosed as filed.
var reCounterProposal = regexp.MustCompile(`^Zustimmung \(Gegenvorschlag mit (\d+) JA, (\d+) NEIN, (\d+) ENTH\.?\)?$`)

// approvals say what Ja supported where an entry reads "Zustimmung" and
// nothing more. Only these kinds of business are listed, because on others the
// bare word misleads: Behördeninitiative 376/2021 was rejected by a
// "Zustimmung mit 167 JA", and on Postulat 208/2021 the counts belong to a
// proposal on how to write it off.
var approvals = map[string]string{
	"Vorlage":              "Zustimmung zur Vorlage",
	"Geschäftsbericht":     "Genehmigung des Geschäftsberichts",
	"Rechenschaftsbericht": "Genehmigung des Rechenschaftsberichts",
	"Tätigkeitsbericht":    "Genehmigung des Tätigkeitsberichts",
}

// qualified are the readings of an entry's bracketed qualifier. An unlisted
// one is not read: "(Abschreibung Postulat)" on 377/2020 gives the counts of a
// different proposal.
var qualified = map[string]question{
	"Ablehnung PI":     {yes: "Ablehnung der Initiative", outcome: outcomeRejected},
	"Abl. PI":          {yes: "Ablehnung der Initiative", outcome: outcomeRejected},
	"Ablehnung EI":     {yes: "Ablehnung der Initiative", outcome: outcomeRejected},
	"Ablehnung VI":     {yes: "Ablehnung der Initiative", outcome: outcomeRejected},
	"Nichteintreten":   {yes: "Nichteintreten", outcome: outcomeNotEntered},
	"Genehmigung Wahl": {yes: "Genehmigung der Wahl", outcome: outcomeAccepted},
}

// referable reports whether a business is one the chamber refers to the
// Regierungsrat ("überweist") rather than adopts.
func referable(affairType string) bool {
	return strings.HasSuffix(affairType, "Motion") || strings.HasSuffix(affairType, "Postulat")
}

// entryVote is a history entry that states one vote's counts.
type entryVote struct {
	yes, no, abstention int
	question            question
}

// readEntry reads a history entry's title, or reports false for one that
// states no counts, contradicts itself or is worded in a way not known here.
func readEntry(title, affairType string) (entryVote, bool) {
	title = strings.Join(strings.Fields(title), " ")

	if m := reCounterProposal.FindStringSubmatch(title); m != nil {
		e := entryVote{yes: atoi(m[1]), no: atoi(m[2]), abstention: atoi(m[3]),
			question: question{yes: "Zustimmung zum Gegenvorschlag", decision: "Ja", outcome: outcomeAccepted}}
		return e, e.yes > e.no
	}

	m := reEntry.FindStringSubmatch(title)
	if m == nil || m[4] == m[6] {
		return entryVote{}, false
	}
	verb, initiative, qualifier := m[1], m[2], m[8]
	e := entryVote{yes: atoi(m[3]), no: atoi(m[5]), abstention: atoi(m[7])}
	if m[4] == "NEIN" {
		e.yes, e.no = e.no, e.yes
	}
	carried := e.yes > e.no

	switch {
	case verb == "Ablehnung" && initiative != "" && qualifier == "" && carried:
		e.question = qualified["Ablehnung "+initiative]
	case initiative != "":
		return entryVote{}, false
	case verb == "Zustimmung" && qualifier != "" && carried:
		e.question = qualified[qualifier]
	case verb == "Zustimmung" && qualifier == "" && carried:
		e.question = question{yes: approvals[affairType], outcome: outcomeAccepted}
	case verb == "Überweisung an Regierungsrat" && qualifier == "" && carried && referable(affairType):
		e.question = question{yes: "Überweisung an den Regierungsrat", outcome: outcomeReferred}
	case verb == "Ablehnung" && qualifier == "" && e.no > e.yes && referable(affairType):
		e.question = question{yes: "Überweisung an den Regierungsrat", outcome: outcomeRejected}
	}
	if e.question.yes == "" {
		return entryVote{}, false
	}
	e.question.decision = "Nein"
	if carried {
		e.question.decision = "Ja"
	}
	return e, true
}

// atoi reads digits a pattern has already matched.
func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// questionFromMeaning reads the voting's own meaning_of_yes. It is always
// printed. An outcome is stated only where the wording names the business as a
// whole; "Annahme des Minderheitsantrags" says nothing about what became of it.
func questionFromMeaning(meaning, affairType, decision string) question {
	q := question{yes: meaning, decision: decision}
	s := strings.ToLower(meaning)
	carried := strings.EqualFold(decision, "Ja")
	if (!carried && !strings.EqualFold(decision, "Nein")) || strings.Contains(s, "antrag") {
		return q
	}
	switch {
	case strings.HasPrefix(s, "nichteintreten"):
		if carried {
			q.outcome = outcomeNotEntered
		}
	case strings.HasPrefix(s, "ablehnung"):
		// Not rejecting the business is not yet adopting it.
		if carried {
			q.outcome = outcomeRejected
		}
	case strings.HasPrefix(s, "überweisung") && referable(affairType):
		q.outcome = outcomeRejected
		if carried {
			q.outcome = outcomeReferred
		}
	case (strings.HasPrefix(s, "zustimmung") || strings.HasPrefix(s, "annahme") || strings.HasPrefix(s, "genehmigung")) &&
		approvals[affairType] != "":
		q.outcome = outcomeRejected
		if carried {
			q.outcome = outcomeAccepted
		}
	}
	return q
}

// applyQuestions gives each ordinary Ja/Nein vote its question and, where that
// says what became of the business, its verdict. A vote without one loses the
// API's decision and is flagged, so its post says that the meaning of Ja
// and Nein was not published.
//
// Threshold ballots and roll calls get neither: they are labelled with their
// type, and their decision only says that Ja outnumbered a Nein that is always
// zero (see binaryBallotTypes).
func (c *Client) applyQuestions(vs []votes.Vote) {
	for i := range vs {
		v := &vs[i]
		decision := v.Decision
		v.Decision = ""
		if !ballotStatesItsOutcome(v.Type) {
			continue
		}
		q, ok := question{}, false
		if meaning := c.meanings[v.SourceID]; meaning != "" {
			q, ok = questionFromMeaning(meaning, strings.TrimSpace(v.Affair.Type), decision), true
		} else {
			q, ok = c.questionFromHistory(*v, vs)
		}
		if !ok {
			v.MeaningUnpublished = true
			continue
		}
		v.Question = "Ja: " + q.yes
		if q.outcome != "" {
			v.Decision, v.Outcome = q.decision, q.outcome
		}
	}
}

// questionFromHistory finds the entry of the vote's own day that states its
// counts. An entry names no vote, so the counts are the only link, and they
// have to match exactly and single out one vote and one reading: on 6087 three
// votes ended 174 to 0. Some entries carry wrong counts (107 to 65 filed for
// the 158 to 0 on 258/2025) and match nothing.
func (c *Client) questionFromHistory(v votes.Vote, all []votes.Vote) (question, bool) {
	if v.Affair.ID == "" || v.Yes == nil || v.No == nil {
		return question{}, false
	}
	for _, o := range all {
		if o.SourceID != v.SourceID && o.Affair.ID == v.Affair.ID && o.DateString() == v.DateString() &&
			o.Yes != nil && o.No != nil && *o.Yes == *v.Yes && *o.No == *v.No {
			return question{}, false
		}
	}
	var found question
	for _, e := range c.affairHistory(v.Affair.ID) {
		if date := deref(e.Date); len(date) < 10 || date[:10] != v.DateString() {
			continue
		}
		entry, ok := readEntry(deref(e.TitleDe), strings.TrimSpace(v.Affair.Type))
		if !ok || entry.yes != *v.Yes || entry.no != *v.No || (v.Abstention != nil && entry.abstention != *v.Abstention) {
			continue
		}
		if found.yes != "" && found != entry.question {
			return question{}, false
		}
		found = entry.question
	}
	return found, found.yes != ""
}

// affairHistory returns the entries the parliament filed on a business, asking
// once per business and run. A failure costs the question and so the verdict,
// not the post.
func (c *Client) affairHistory(affairID string) []eventDTO {
	if events, ok := c.histories[affairID]; ok {
		return events
	}
	var events []eventDTO
	for page := 0; page < completionMaxPages; page++ {
		var resp eventsResponse
		params := url.Values{}
		params.Set("limit", strconv.Itoa(pageSize))
		params.Set("offset", strconv.Itoa(page*pageSize))
		if err := c.get(fmt.Sprintf("/affairs/%s/events", affairID), params, &resp); err != nil {
			log.Printf("⚠️  openparldata: could not fetch the history of affair %s: %v", affairID, err)
			break
		}
		events = append(events, resp.Data...)
		if len(resp.Data) < pageSize {
			break
		}
	}
	c.histories[affairID] = events
	return events
}
