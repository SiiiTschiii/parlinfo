package voteformat

import (
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// NextStep is what a group's posts say about the business's next step, as the
// label and the source's text. The label, Words.NextStep, is the one piece of
// the line that is ours; what follows it is the source's: ("Nächster Schritt:", "In Kommission des
// Ständerats") for a business that goes on. For one this vote ended there is
// no next step, so the label is the source's own heading for a business's
// status instead — ("Stand der Beratungen:", "Erledigt") as parlament.ch's
// business page prints it. A bare "Erledigt" would not say what is settled.
// Where the step after this vote is not known (votes.Process.Open) there is
// either nothing to say, or a line that holds whichever it is, under its own
// heading: ("Noch nicht endgültig:", "Schlussabstimmung beider Räte steht
// aus"). Both are empty when the group reports no process; see
// votes.GroupProcess.
//
// The card and the text posts render it each in their own way — the card sets
// the label in bold — so it is returned in parts rather than as one line.
//
// A group whose votes' bills stand apart (votes.BillProcessSource) has no
// process it shares; it says a next step only where every vote's bill has the
// same one, and nothing where any differs or has none.
func NextStep(group []votes.Vote) (label, text string) {
	label, text, _ = nextStep(group)
	return label, text
}

// NextStepLine is NextStep as a text post prints it, or "" when the group
// reports no process: "➡️ Nächster Schritt: In Kommission des Ständerats",
// for a business this vote ended "🏁 Stand der Beratungen: Erledigt", and for
// one whose next step is not known "⏳ Noch nicht endgültig: Schlussabstimmung
// beider Räte steht aus".
func NextStepLine(group []votes.Vote) string {
	label, text, marker := nextStep(group)
	if text == "" {
		return ""
	}
	return marker + " " + label + " " + text
}

// nextStep is NextStep with the marker NextStepLine sets before it.
func nextStep(group []votes.Vote) (label, text, marker string) {
	if p := votes.GroupProcess(group); p != nil {
		return processStep(p, groupLanguage(group))
	}
	if len(group) < 2 {
		return "", "", ""
	}
	for i, v := range group {
		p := votes.VoteProcess(v)
		if p == nil {
			return "", "", ""
		}
		l, t, m := processStep(p, groupLanguage(group))
		if t == "" || (i > 0 && (l != label || t != text || m != marker)) {
			return "", "", ""
		}
		label, text, marker = l, t, m
	}
	return label, text, marker
}

// processStep is what one process says about the next step, with its marker.
func processStep(p *votes.Process, l votes.Language) (label, text, marker string) {
	next := strings.TrimSpace(p.Next)
	switch {
	case next == "":
		return "", "", ""
	case p.Ended():
		return strings.TrimSpace(p.StatusLabel), next, "🏁"
	case p.Open():
		return strings.TrimSpace(p.StatusLabel), next, "⏳"
	}
	return W(l).NextStep, next, "➡️"
}
