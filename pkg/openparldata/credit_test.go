package openparldata

import (
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Each recorded Vorlage grants money in a way the Kantonsrat's motions are
// laid out: the government's motion alone, a committee's after it (once
// revised by the government in between), a minority's motion before clause
// I or after it, a committee's footnote falling between two clauses, and a
// first clause numbered "1." before a "II.".
func TestSummary_Credit(t *testing.T) {
	cases := []struct {
		name         string
		group        []votes.Vote
		source, want string
	}{
		{
			name:   "committee's motion, the formal clauses left out unmarked",
			group:  voteOn("302755", "Vorlage", "6082", "Objektkredit Beitrag an den Kanton Jura zur Deckung einer Zahlungslücke im Finanzausgleich"),
			source: "Antrag der Kommission für Staat und Gemeinden vom 26. Juni 2026",
			want:   "Für einen Beitrag an den Kanton Jura zur Deckung einer Zahlungslücke im Finanzausgleich aufgrund des Kantonswechsels von Moutier wird ein Objektkredit von Fr.\u00a016\u00a0281\u00a0390 zulasten der Erfolgsrechnung der Leistungsgruppe Nr.\u00a04960, Nationaler Finanzausgleich, bewilligt.",
		},
		{
			name:   "a minority's motion after clause I, a further clause after it",
			group:  voteOn("295207", "Vorlage", "6073", "Staatsbeitrag für den Bau einer neuen Tramlinie nach Zürich Affoltern zwischen Brunnenhof und Holzerhurd"),
			source: "Antrag der Kommission für Energie, Verkehr und Umwelt vom 29. September 2026",
			want:   "Für den Bau einer neuen Tramlinie nach Zürich Affoltern zwischen den Haltestellen Brunnenhof und Holzerhurd wird der Stadt Zürich an die beitragsberechtigten Kosten von Fr.\u00a0448\u00a0500\u00a0000 ein Staatsbeitrag von 81,5%, höchstens aber Fr.\u00a0365\u00a0500\u00a0000 (einschliesslich nicht rückforderbarer MWSt) zulasten der Investitionsrechnung der Leistungsgruppe Nr.\u00a05920, Verkehrsfonds, zugesichert. […]",
		},
		{
			name:   "a minority's motion before clause I, the footnote between clauses",
			group:  voteOn("247676", "Vorlage", "6031", "Staatsbeitrag Bau Verlängerung Glattalbahn, Flughafen bis Kloten Industrie, Objektkredite Velohauptverbindung und Hochwasserschutzmassnahmen in Kloten"),
			source: "Antrag der Kommission für Energie, Verkehr und Umwelt vom 17. März 2026",
			want:   "Für den Bau der Verlängerung der Glattalbahn (Flughafen bis Kloten Industrie) wird der VBG Verkehrsbetriebe Glattal AG ein Staatsbeitrag von höchstens Fr.\u00a0303\u00a0100\u00a0000 (einschliesslich nicht rückforderbare MWSt) zulasten der Investitionsrechnung der Leistungsgruppe Nr.\u00a05920, Verkehrsfonds, zugesichert. […]",
		},
		{
			name:   "the government's motion alone, clause 1. before II.",
			group:  voteOn("338152", "Vorlage", "6122", "Zusätzlicher Beitrag aus dem Denkmalpflegefonds an die Stiftung Gasometer Schlieren für die Errichtung eines Schutzdaches und die Gesamtsanierung des Gebäudes"),
			source: "Antrag des Regierungsrates vom 2. September 2026",
			want:   "Die Gewährung des zusätzlichen Beitrags von Fr.\u00a0304\u00a0208, insgesamt Fr.\u00a02\u00a0524\u00a0332, aus dem Denkmalpflegefonds an die Stiftung Gasometer Schlieren für die Errichtung eines Schutzdaches und die Gesamtsanierung des Gebäudes wird genehmigt.",
		},
		{
			name:   "Finanzkommission, a minority refusing the grant",
			group:  voteOn("219008", "Vorlage", "5970", "Beitrag aus dem Gemeinnützigen Fonds an die Stadt Zürich für das Projekt Eurovision Song Contest 2025"),
			source: "Antrag der Finanzkommission vom 4. Juli 2024",
			want:   "Die Gewährung eines Beitrags von Fr. 5 000 000 aus dem Gemeinnützigen Fonds an die Stadt Zürich für das Projekt Eurovision Song Contest 2025 wird genehmigt.",
		},
		{
			// The government revised its motion ("5920 a"), and the
			// committee doubled the amount in its own ("5920 b").
			name:   "the committee's amount, not the government's",
			group:  voteOn("182215", "Vorlage", "5920", "Objektkredit für die Umsetzung der kantonalen Volksinitiative für eine psychisch gesunde Jugend"),
			source: "Antrag der Kommission für soziale Sicherheit und Gesundheit vom 29. Oktober 2024",
			want:   "Für die Umsetzung der kantonalen Volksinitiative für eine psychisch gesunde Jugend (Gesunde Jugend Jetzt!) wird ein Objektkredit von Fr. 10 670 000 für die Jahre 2026 bis 2029 bewilligt. […]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t)
			s, err := c.Summary(tc.group)
			if err != nil {
				t.Fatalf("Summary: %v", err)
			}
			if s == nil {
				t.Fatal("no summary")
			}
			if err := s.Validate(); err != nil {
				t.Errorf("Validate: %v", err)
			}
			if s.Kind != votes.SummaryBill || s.Site != "kantonsrat.zh.ch" || s.Asked != "" {
				t.Errorf("summary = %+v", *s)
			}
			if s.Source != tc.source {
				t.Errorf("Source = %q, want %q", s.Source, tc.source)
			}
			if s.Change != tc.want {
				t.Errorf("Change =\n%q\nwant\n%q", s.Change, tc.want)
			}
		})
	}
}

// A vote is quoted the motion it was on: the latest filed by its day, never
// one filed after. Before the committee doubled the amount, the card says
// what the government asked for; before any motion granted money, nothing.
func TestSummary_CreditAsOfTheVote(t *testing.T) {
	const title = "Objektkredit für die Umsetzung der kantonalen Volksinitiative für eine psychisch gesunde Jugend"
	on := func(day string) []votes.Vote {
		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		g := voteOn("182215", "Vorlage", "5920", title)
		g[0].Date = d
		return g
	}
	cases := []struct {
		day, source, amount string
	}{
		{"2024-10-29", "Antrag der Kommission für soziale Sicherheit und Gesundheit vom 29. Oktober 2024", "Fr. 10 670 000"},
		{"2024-10-28", "Antrag des Regierungsrates vom 29. Mai 2024", "Fr. 5 670 000"},
		// The government's first motion is on the popular initiative, and
		// grants nothing.
		{"2024-05-28", "", ""},
		{"2023-06-20", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.day, func(t *testing.T) {
			c, _ := newTestClient(t)
			s, err := c.Summary(on(tc.day))
			if err != nil {
				t.Fatalf("Summary: %v", err)
			}
			if tc.source == "" {
				if s != nil {
					t.Errorf("summary = %+v, want none", *s)
				}
				return
			}
			if s == nil {
				t.Fatal("no summary")
			}
			if s.Source != tc.source || !strings.Contains(s.Change, tc.amount) {
				t.Errorf("summary = %q from %q, want %s from %q", s.Change, s.Source, tc.amount, tc.source)
			}
		})
	}
}

// A Vorlage that grants no money gets no card: a law's clause I is the law,
// a report's says only that it is approved.
func TestSummary_CreditNone(t *testing.T) {
	cases := []struct {
		name  string
		group []votes.Vote
	}{
		{"a law", voteOn("336341", "Vorlage", "6115", "Sozialhilfegesetz, Änderung, Hilfe für Schutzbedürftige")},
		{"a report", voteOn("342597", "Vorlage", "6131", "Energiestrategie 2026 und Energieplanung 2026")},
		// The documents are another business's: none is this Vorlage's motion.
		{"number differs", voteOn("302755", "Vorlage", "6083", "Objektkredit Beitrag an den Kanton Jura")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := newTestClient(t)
			s, err := c.Summary(tc.group)
			if err != nil || s != nil {
				t.Errorf("Summary = %+v, %v; want none", s, err)
			}
			if n := len(rec.requests); n != 1 {
				t.Errorf("%d requests, want 1: %v", n, rec.requests)
			}
		})
	}
}

func TestGrantOf(t *testing.T) {
	const head = "Der Kantonsrat,\n\nbeschliesst:\n\n\t I.\t"
	cases := []struct {
		name, text, want string
	}{
		{
			name: "a grant, the formal clauses after it",
			text: head + "Für X wird ein Objektkredit von Fr. 5 bewil-\nligt.\n\n\t II.\tDieser Beschluss untersteht dem fakultativen Referendum.\n\n\t III.\tMitteilung an den Regierungsrat.\n\nBericht\n\nA. Ausgangslage\n\nII. Etwas im Bericht\n",
			want: "Für X wird ein Objektkredit von Fr. 5 bewilligt.",
		},
		{
			name: "a second sentence in clause I",
			text: head + "Für X wird ein Objektkredit von Fr. 5 bewilligt. Davon gehen Fr. 3 zulasten Y.\n\n\t II.\tMitteilung an den Regierungsrat.\n",
			want: "Für X wird ein Objektkredit von Fr. 5 bewilligt. […]",
		},
		{
			name: "a clause of substance after it",
			text: head + "Für X wird ein Objektkredit von Fr. 5 bewilligt.\n\n\t II.\tDer Regierungsrat entscheidet über die Aufteilung.\n",
			want: "Für X wird ein Objektkredit von Fr. 5 bewilligt. […]",
		},
		{
			name: "the report's first heading ends the decision",
			text: head + "Für X wird ein Objektkredit von Fr. 5 bewilligt.\n\n\t II.\tMitteilung an den Regierungsrat.\n\n1. Ausgangslage\n\nII. Etwas im Bericht\n",
			want: "Für X wird ein Objektkredit von Fr. 5 bewilligt.",
		},
		{
			name: "numbered in Arabic",
			text: "beschliesst:\n\n\t 1. Die Gewährung eines Beitrags von Fr. 5 wird genehmigt.\n\n\t 2. Mitteilung an den Regierungsrat.\n\nBericht\n\n1. Ausgangslage\n",
			want: "Die Gewährung eines Beitrags von Fr. 5 wird genehmigt.",
		},
		{
			name: "numbered in Arabic, a clause of substance after it",
			text: "beschliesst:\n\n\t 1. Die Gewährung eines Beitrags von Fr. 5 wird genehmigt.\n\n\t 2. Der Beitrag wird in Raten ausbezahlt.\n\n\t 3. Mitteilung an den Regierungsrat.\n",
			want: "Die Gewährung eines Beitrags von Fr. 5 wird genehmigt. […]",
		},
		{name: "a refusal", text: head + "Der Objektkredit von Fr. 5 wird nicht bewilligt.\n"},
		{name: "no amount", text: head + "Der Bericht wird genehmigt.\n"},
		{name: "not money", text: head + "Die Wahl von A für Fr. 5 wird genehmigt.\n"},
		{name: "a table after a colon", text: head + "Folgende Nachtragskredite werden bewilligt: Fr. 5 Kredit A bewilligt.\n"},
		{name: "a law", text: head + "Das Gesetz vom 1. Mai 2000 wird wie folgt geändert: § 1. Beiträge von Fr. 5 werden gewährt.\n"},
		{name: "no decision", text: "Für X wird ein Objektkredit von Fr. 5 bewilligt.\n"},
		{name: "too long", text: head + "Für " + strings.Repeat("X ", maxCreditQuote) + "wird ein Objektkredit von Fr. 5 bewilligt.\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := grantOf(tc.text); got != tc.want {
				t.Errorf("grantOf = %q, want %q", got, tc.want)
			}
		})
	}
}
