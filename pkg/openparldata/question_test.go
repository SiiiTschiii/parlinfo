package openparldata

import (
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The titles are real entries of 2026. The ones that must not be read are the
// point: each would have put a wrong verdict on a post.
func TestReadEntry(t *testing.T) {
	const referral = "Überweisung an den Regierungsrat"
	for _, tt := range []struct {
		title, affairType string
		yes, no           int // 0, 0 where the entry must not be read
		want              question
	}{
		{"Zustimmung mit 170 JA, 1 NEIN, 0 ENTH. (Ablehnung PI)", "Parlamentarische Initiative", 170, 1, question{"Ablehnung der Initiative", "Ja", outcomeRejected}},
		{"Zustimmung mit 91 JA, 79 NEIN, 0 ENTH. (Abl. PI)", "Parlamentarische Initiative", 91, 79, question{"Ablehnung der Initiative", "Ja", outcomeRejected}},
		{"Ablehnung VI mit 171 JA, 5 NEIN, 0 ENTH.", "Vorlage", 171, 5, question{"Ablehnung der Initiative", "Ja", outcomeRejected}},
		{"Zustimmung (Gegenvorschlag mit 105 JA, 71 NEIN, 0 ENTH.", "Vorlage", 105, 71, question{"Zustimmung zum Gegenvorschlag", "Ja", outcomeAccepted}},
		{"Zustimmung 98 JA, 75 NEIN, 0 ENTH. (Nichteintreten)", "Vorlage", 98, 75, question{"Nichteintreten", "Ja", outcomeNotEntered}},
		{"Zustimmung mit 116 JA, 59 NEIN, 0 ENTH. ", "Vorlage", 116, 59, question{"Zustimmung zur Vorlage", "Ja", outcomeAccepted}},
		{"Überweisung an Regierungsrat mit 92 JA, 82 NEIN, 2 ENTH.", "Postulat", 92, 82, question{referral, "Ja", outcomeReferred}},
		{"Ablehnung mit 95 NEIN, 76 JA, 0 ENTH.", "Postulat", 76, 95, question{referral, "Nein", outcomeRejected}},

		// Rejected the initiative, though it says only "Zustimmung" (376/2021).
		{"Zustimmung mit 167 JA, 0 NEIN, 0 ENTH.", "Behördeninitiative", 0, 0, question{}},
		// Counts of a proposal on how to write the Postulat off.
		{"Zustimmung mit 114 JA, 55 NEIN, 0 ENTH.", "Postulat", 0, 0, question{}},
		{"Zustimmung mit 99 JA, 74 NEIN, 0 ENTH. (Abschreibung Postulat)", "Postulat", 0, 0, question{}},
		// A committee's motion, not the business.
		{"Ablehnung Kommissionsantrag mit 88 NEIN, 87 JA, 0 ENTH.", "Motion", 0, 0, question{}},
		// Ja and Nein swapped: a rejection cannot have a Ja majority.
		{"Ablehnung mit 74 NEIN, 102 JA, 0 ENTH.", "Motion", 0, 0, question{}},
		{"Ablehnung mit 95 NEIN, 76 JA, 0 ENTH.", "Vorlage", 0, 0, question{}},
		{"Zustimmung (Ausgabenbremse 141 Stimmen)", "Vorlage", 0, 0, question{}},
		{"Abschluss 1. Lesung", "Vorlage", 0, 0, question{}},
	} {
		got, ok := readEntry(tt.title, tt.affairType)
		if ok != (tt.want.yes != "") {
			t.Errorf("readEntry(%q, %s): read = %v", tt.title, tt.affairType, ok)
			continue
		}
		if ok && (got.yes != tt.yes || got.no != tt.no || got.question != tt.want) {
			t.Errorf("readEntry(%q, %s) = %+v, want %d:%d %+v", tt.title, tt.affairType, got, tt.yes, tt.no, tt.want)
		}
	}
}

func TestQuestionFromMeaning(t *testing.T) {
	for _, tt := range []struct{ meaning, affairType, decision, wantOutcome string }{
		{"Ablehnung der Parlamentarischen Initiative", "Parlamentarische Initiative", "Ja", outcomeRejected},
		{"Ablehnung der Parlamentarischen Initiative", "Parlamentarische Initiative", "Nein", ""},
		{"Zustimmung zur Vorlage", "Vorlage", "Nein", outcomeRejected},
		{"Überweisung des Postulats", "Postulat", "Ja", outcomeReferred},
		{"Zustimmung zum Mehrheitsantrag", "Vorlage", "Ja", ""},
		{"Zustimmung zur Vorlage", "Vorlage", "", ""},
	} {
		got := questionFromMeaning(tt.meaning, tt.affairType, tt.decision)
		if got.yes != tt.meaning || got.outcome != tt.wantOutcome {
			t.Errorf("questionFromMeaning(%q, %s, %q) = %+v, want outcome %q", tt.meaning, tt.affairType, tt.decision, got, tt.wantOutcome)
		}
	}
}

// Runs the lookup through the pipeline on the recorded sitting of 06.07.2026:
// one report whose entry matches its vote, and Vorlage 6087, whose entry says
// 174 to 0 where three of its votes ended that way.
func TestGroupByAffairStatesAVerdictOnlyWithTheQuestion(t *testing.T) {
	c, rec := newTestClient(t)
	// Naming the motion must not be enough for a verdict.
	vs := upstreamVerdictVotes(t, c, "Normal")
	groups, err := c.GroupByAffair(vs)
	if err != nil {
		t.Fatalf("GroupByAffair: %v", err)
	}

	var report, budget []votes.Vote
	for _, g := range groups {
		switch g[0].Affair.Number {
		case "207/2026":
			report = g
		case "6087":
			budget = g
		}
	}
	if len(report) != 1 || len(budget) != 5 {
		t.Fatalf("fixtures changed: %d and %d votes", len(report), len(budget))
	}
	if v := report[0]; v.Question != "Ja: Genehmigung des Tätigkeitsberichts" || v.Decision != "Ja" || v.Outcome != outcomeAccepted || v.QuestionUnpublished {
		t.Errorf("207/2026: %q, %q, %q, unpublished %v", v.Question, v.Decision, v.Outcome, v.QuestionUnpublished)
	}
	for _, v := range budget {
		if v.Question != "" || v.Decision != "" || v.Outcome != "" || !v.QuestionUnpublished {
			t.Errorf("6087 at %d:%d: %q, %q, %q, unpublished %v", *v.Yes, *v.No, v.Question, v.Decision, v.Outcome, v.QuestionUnpublished)
		}
	}
	if n := rec.countMatching("/affairs/313093/events"); n != 1 {
		t.Errorf("asked for the history of one business %d times, want once", n)
	}
}

func TestGroupByAffairPrefersTheMeaningOfYes(t *testing.T) {
	c, _ := newTestClient(t)
	vs := upstreamVerdictVotes(t, c, "Normal")
	c.meanings[vs[0].SourceID] = "Nichteintreten"
	groups, err := c.GroupByAffair(vs)
	if err != nil {
		t.Fatalf("GroupByAffair: %v", err)
	}
	v, ok := findVote(groups, vs[0].SourceID)
	if !ok || v.Question != "Ja: Nichteintreten" || v.Outcome != outcomeNotEntered {
		t.Errorf("found %v: %q, %q", ok, v.Question, v.Outcome)
	}
}

// Only an ordinary ballot lacks a question. Quorum votes, spending brakes and
// roll calls are labelled with their type instead.
func TestGroupByAffairFlagsOnlyOrdinaryBallots(t *testing.T) {
	for _, ballot := range []string{"Quorum", "Ausgabenbremse", votes.AttendanceType, ""} {
		c, _ := newTestClient(t)
		vs := upstreamVerdictVotes(t, c, ballot)
		groups, err := c.GroupByAffair(vs)
		if err != nil {
			t.Fatalf("GroupByAffair: %v", err)
		}
		for _, want := range vs {
			if v, ok := findVote(groups, want.SourceID); !ok || v.QuestionUnpublished || v.Question != "" {
				t.Errorf("%q vote %s: found %v, question %q, unpublished %v", ballot, want.SourceID, ok, v.Question, v.QuestionUnpublished)
			}
		}
	}
}
