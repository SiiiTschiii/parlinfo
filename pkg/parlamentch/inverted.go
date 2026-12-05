package parlamentch

import (
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// A Gesamt- or Schlussabstimmung is nearly always put as "Ja: Annahme der
// Vorlage". Rarely, when the committee's majority proposes to reject the bill,
// the chamber is asked the other way round:
//
//	Ja:   Antrag der Mehrheit (Ablehnung der Vorlage)
//	Nein: Antrag der Minderheit Kaufmann (Annahme der Vorlage)
//
// On 03.12.2026 the Voranschlag 2027 was put that way and rejected, 113 Ja to
// 65 Nein, and the post said "Angenommen, 113 Ja": decisionFor took Ja to mean
// adoption, as it does on every other such vote. The service's data was right;
// the reading was wrong.
//
// Such a vote is posted counted the way the Bulletin states it, "Für Annahme
// des Entwurfes ... 65 Stimmen, Dagegen ... 113 Stimmen": Ja and Nein are
// swapped, member by member, so Ja is for the bill on every overall vote a
// reader sees, the verdict follows from the counts as everywhere else, and the
// Fraktion table shows who backed the bill. The post says what was swapped and
// why below the title (see invertedQuestion), because the Abstimmungsprotokoll
// it links counts the other way.

// isInverted reports whether a vote's Ja rejected the bill and its Nein adopted
// it. Both meanings must say so: a vote whose Ja is "Antrag der Mehrheit" with
// no word on the bill is not read as anything.
func isInverted(meaningYes, meaningNo string) bool {
	return saysReject(meaningYes) && saysAdopt(meaningNo)
}

// The meanings are typed by hand, in German or French whatever the feed's
// language. These are the forms they have taken on overall votes since 2019.
var (
	rejectWords = []string{"ablehnung der vorlage", "rejeter le projet", "rejet du projet"}
	adoptWords  = []string{"annahme der vorlage", "adopter le projet", "approuver le projet", "adoption du projet"}
)

func saysReject(meaning string) bool { return containsAny(meaning, rejectWords) }
func saysAdopt(meaning string) bool  { return containsAny(meaning, adoptWords) }

func containsAny(s string, words []string) bool {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// invert swaps a vote's Ja and Nein, in its totals and in every member's
// choice, and states the verdict again from the swapped counts.
func invert(v *votes.Vote) {
	if v.Yes == nil || v.No == nil {
		return
	}
	v.Yes, v.No = v.No, v.Yes
	for i := range v.MemberVotes {
		switch v.MemberVotes[i].Choice {
		case "Ja":
			v.MemberVotes[i].Choice = "Nein"
		case "Nein":
			v.MemberVotes[i].Choice = "Ja"
		}
	}
	v.Decision = decisionFor(*v.Yes, *v.No)
}

// invertedQuestion is the line below an inverted vote's title: what Ja counts
// now, and who had proposed rejection, where the meaning names the majority.
//
//	Ja: Annahme der Vorlage (die Kommissionsmehrheit beantragte Ablehnung)
func invertedQuestion(l votes.Language, meaningYes string) string {
	w := invertedWords[l.OrGerman()]
	lower := strings.ToLower(meaningYes)
	if strings.Contains(lower, "mehrheit") || strings.Contains(lower, "majorité") {
		return w.yes + ": " + w.adopt + " (" + w.majority + ")"
	}
	return w.yes + ": " + w.adopt + " (" + w.other + ")"
}

var invertedWords = map[votes.Language]struct{ yes, adopt, majority, other string }{
	votes.German:  {"Ja", "Annahme der Vorlage", "die Kommissionsmehrheit beantragte Ablehnung", "im Rat stand Ja für Ablehnung"},
	votes.French:  {"Oui", "adopter le projet", "la majorité de la commission proposait le rejet", "au conseil, oui valait rejet"},
	votes.Italian: {"Sì", "adottare il disegno", "la maggioranza della commissione proponeva di respingerlo", "in Consiglio sì valeva respingere"},
}
