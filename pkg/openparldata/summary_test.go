package openparldata

import (
	"strings"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// voteOn is a vote on a Kantonsrat business, as enrichment leaves it.
func voteOn(id, typ, number, title string) []votes.Vote {
	return []votes.Vote{{Affair: votes.Affair{ID: id, Type: typ, Number: number, Title: title}}}
}

// Each recorded business is laid out a way the Kantonsrat files them: spaced
// headings and plain ones, a member's filing and a committee's, a title that
// wraps over a blank line, a typo in the KR-Nr., a footnote, and a
// Stellungnahme of the Regierungsrat beside the filed text.
func TestSummary_FiledText(t *testing.T) {
	cases := []struct {
		name                    string
		group                   []votes.Vote
		kind                    votes.SummaryKind
		want                    string // the whole text, when set
		prefix, suffix, without string
	}{
		{
			name:  "motion, spaced heading, words broken at line ends",
			group: voteOn("297067", "Motion", "87/2026", "Kantonale J+S-Beiträge"),
			kind:  votes.SummaryMotion,
			want:  "Der Regierungsrat wird aufgefordert die gesetzlichen Grundlagen auszuarbeiten, damit ergänzend zum Bundesgesetz über die Förderung von Sport und Bewegung (SpoFöG) kantonale Jugend + Sport-Beiträge (J+S-Beiträge), finanziert aus Mitteln des allgemeinen Staatshaushaltes, an Breitensportvereine ausgerichtet werden können.",
		},
		{
			name:  "committee motion, title wrapped over a blank line",
			group: voteOn("287065", "Motion", "396/2025", "Schutz der Privatadressen politisch engagierter Personen bei Volksinitiativen"),
			kind:  votes.SummaryMotion,
			want:  "Der Regierungsrat wird aufgefordert, in Anlehnung an den Bericht zum Postulat 104/2024 «Wahrung aller politischen Rechte ohne zwingende Veröffentlichung der Privatadresse» das Gesetz über die politischen Rechte (GPR) dahingehend anzupassen, dass Mitglieder einer kommunalen oder kantonalen Volksinitiative ihre Privatadresse nicht zwingend veröffentlichen müssen.",
		},
		{
			name:  "postulate, plain heading, a footnote and an elision",
			group: voteOn("342149", "Postulat", "404/2026", "Förderung von Wohnraum für Menschen in Ausbildung"),
			kind:  votes.SummaryPostulate,
			want:  "Die Regierung wird aufgefordert zu prüfen, wie der Kanton Zürich die Schaffung und Förderung von bezahlbarem Wohnraum für Personen in Ausbildung gezielt unterstützen kann. Dabei sollen insbesondere die Möglichkeit von Um- und Zwischennutzungen von kantonalen Liegenschaften sowie die Förderung innovativer Wohnmodelle wie generationen-übergreifendes Wohnen und die Unterstützung bestehender Wohnbauprogramme geprüft werden.",
		},
		{
			name:   "postulate with a numbered list",
			group:  voteOn("343380", "Postulat", "450/2026", "Umweltschutz auf Augenhöhe mit den Bewirtschaftern"),
			kind:   votes.SummaryPostulate,
			prefix: "Der Regierungsrat wird eingeladen, aufzuzeigen, wie er zukünftig die Anliegen des Umweltschutzes auf Augenhöhe",
			suffix: "3. Übergangsverträge dürfen maximal eine Laufzeit von acht Jahren haben und brauchen klar definierte Kündigungsgründe.",
		},
		{
			name:   "urgent postulate, KR-Nr. typed twice",
			group:  voteOn("285929", "Dringliches Postulat", "398/2025", "Prämienverbilligungen müssen bei den tiefen und mittleren Einkommen ankommen: Analyse des Nicht-Bezugs und Ausarbeitung von Massnahmen"),
			kind:   votes.SummaryPostulate,
			prefix: "Der Regierungsrat wird eingeladen, den Nicht-Bezug von Individueller Prämienverbilligung (IPV) genauer zu analysieren.",
			suffix: "Es sollen inbesondere auch Lösungen anderer Kantone in die Analyse miteinbezogen werden.",
		},
		{
			name:    "parliamentary initiative of the Geschäftsleitung, over pages",
			group:   voteOn("297068", "Parlamentarische Initiative", "89/2026", "Revision des Budgetverfahrens"),
			kind:    votes.SummaryInitiative,
			prefix:  "I. Die Verfassung des Kantons Zürich vom 27. Februar 2005 wird wie folgt geändert:",
			suffix:  "Abs. 4 wird aufgehoben.",
			without: "- 2 -",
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
			if s.Kind != tc.kind || s.Site != "kantonsrat.zh.ch" || s.Change != "" || s.Source != "" {
				t.Errorf("summary = %+v", *s)
			}
			if tc.want != "" && s.Asked != tc.want {
				t.Errorf("Asked =\n%q\nwant\n%q", s.Asked, tc.want)
			}
			if !strings.HasPrefix(s.Asked, tc.prefix) || !strings.HasSuffix(s.Asked, tc.suffix) {
				t.Errorf("Asked =\n%q\nwant it to run from %q to %q", s.Asked, tc.prefix, tc.suffix)
			}
			if tc.without != "" && strings.Contains(s.Asked, tc.without) {
				t.Errorf("Asked contains %q:\n%s", tc.without, s.Asked)
			}
			if strings.Contains(s.Asked, "Begründung") || strings.Contains(s.Asked, "\n") {
				t.Errorf("Asked runs past the demand:\n%s", s.Asked)
			}
		})
	}
}

// What the card cannot quote faithfully, it does not show — and a kind of
// business with no demand to quote costs no request.
func TestSummary_None(t *testing.T) {
	cases := []struct {
		name     string
		group    []votes.Vote
		requests int
	}{
		{"an Anfrage asks questions", voteOn("297067", "Anfrage", "87/2026", "Kantonale J+S-Beiträge"), 0},
		{"an Einzelinitiative is a letter", voteOn("297067", "Einzelinitiative", "87/2026", "Kantonale J+S-Beiträge"), 0},
		{"no business", []votes.Vote{{}}, 0},
		{"no votes", nil, 0},
		// The title the API gives is not the one the text was filed under:
		// where the demand starts cannot be told, so there is no card.
		{"title differs", voteOn("297067", "Motion", "87/2026", "Kantonale Sportbeiträge"), 1},
		// A title cut short matches the start of the filed one; the rest of
		// it must not be quoted as the demand.
		{"title cut short", voteOn("297067", "Motion", "87/2026", "Kantonale"), 1},
		// The heading names another kind: the text found is not this
		// business's filing.
		{"kind differs", voteOn("297067", "Postulat", "87/2026", "Kantonale J+S-Beiträge"), 1},
		{"number differs", voteOn("297067", "Motion", "88/2026", "Kantonale J+S-Beiträge"), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := newTestClient(t)
			s, err := c.Summary(tc.group)
			if err != nil || s != nil {
				t.Errorf("Summary = %+v, %v; want none", s, err)
			}
			if n := len(rec.requests); n != tc.requests {
				t.Errorf("%d requests, want %d: %v", n, tc.requests, rec.requests)
			}
		})
	}
}

// Another body's documents are laid out its own way; the Kantonsrat's rules
// do not apply to them.
func TestSummary_OtherBody(t *testing.T) {
	c, rec := newTestClient(t)
	c.bodyKey = "261"
	s, err := c.Summary(voteOn("297067", "Motion", "87/2026", "Kantonale J+S-Beiträge"))
	if err != nil || s != nil || len(rec.requests) != 0 {
		t.Errorf("Summary = %+v, %v after %d requests; want none and no request", s, err, len(rec.requests))
	}
}

// A source that cannot be reached is an error, which the post survives
// without the card.
func TestSummary_Unreachable(t *testing.T) {
	c, _ := newTestClient(t)
	c.maxAttempts = 1
	if _, err := c.Summary(voteOn("999999", "Motion", "1/2026", "Nichts")); err == nil {
		t.Error("no error for a missing docs listing")
	}
}

// A filing without its reasons has no end to its demand.
func TestDemandOf_NeedsReasons(t *testing.T) {
	text := "KR-Nr. 1/2026\n\nMotion von A (SP, Zürich)\n\nbetreffend Etwas\n\nDer Regierungsrat wird beauftragt, etwas zu tun.\n"
	if got := filedDemand([]docDTO{{Text: text}}, "Motion", "1/2026", "Etwas"); got != "" {
		t.Errorf("got %q", got)
	}
	if got := filedDemand([]docDTO{{Text: text + "\nBegründung:\nWeil.\n"}}, "Motion", "1/2026", "Etwas"); got != "Der Regierungsrat wird beauftragt, etwas zu tun." {
		t.Errorf("with reasons: got %q", got)
	}
}

func TestTidy(t *testing.T) {
	cases := map[string]string{
		"damit ergän-\nzend zum":        "damit ergänzend zum",     // a word the PDF broke
		"Be-\n\ndeutung":                "Bedeutung",               // over a blank line
		"Jugend + Sport-\nBeiträge":     "Jugend + Sport-Beiträge", // a compound
		"Grund- \nund Quellwasser":      "Grund- und Quellwasser",  // an elision
		"Bau-\nund Planungsrichtlinien": "Bau- und Planungsrichtlinien",
		"in Ausbildung1 gezielt":        "in Ausbildung gezielt", // a footnote
		"80 m2 und CO2 sowie Art. 5":    "80 m2 und CO2 sowie Art. 5",
		"Ende.\n\n- 2 - \n\nC. Weiter":  "Ende. C. Weiter", // a page number
		"  viel   \n  Raum  ":           "viel Raum",
		"Fr.\u200616\u2009281\u202f390": "Fr.\u00a016\u00a0281\u00a0390", // thin spaces
	}
	for in, want := range cases {
		if got := tidy(in); got != want {
			t.Errorf("tidy(%q) = %q, want %q", in, got, want)
		}
	}
}

// Only the earliest filing is quoted. Where it cannot be read, a later
// document that can — a corrected version, a debate's minutes — is no
// stand-in: the card would call it the filed text.
func TestFiledDemand_OnlyTheEarliest(t *testing.T) {
	filed := "KR-Nr. 1/2026\n\nMotion von A (SP, Zürich)\n\nbetreffend Etwas\n\n%s\n\nBegründung:\nWeil.\n"
	docs := []docDTO{
		{Date: "2026-03-10T00:00:00", URL: "b/2/pdf", Text: strings.Replace(filed, "%s", "Der Regierungsrat wird beauftragt, mehr zu tun.", 1)},
		// The filing, without the reasons it cannot be cut without.
		{Date: "2026-03-09T00:00:00", URL: "b/1/pdf", Text: strings.Replace(filed, "%s\n\nBegründung:", "Der Regierungsrat wird beauftragt, etwas zu tun.", 1)},
	}
	if got := filedDemand(docs, "Motion", "1/2026", "Etwas"); got != "" {
		t.Errorf("got %q, want none", got)
	}
}
