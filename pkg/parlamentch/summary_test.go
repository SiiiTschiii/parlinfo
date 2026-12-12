package parlamentch

import (
	"strings"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Shaped like the service's InitialSituation for a bill: the Federal
// Council's release on its message, under a bold title, then a committee's.
const billSituation = `<h2 class="Titel_d"><strong>Medienmitteilung des Bundesrates vom 05.06.2026</strong></h2>` +
	`<p><strong>Bundesrat will Tierseuchen besser bekämpfen</strong></p>` +
	`<p>Der Bundesrat hat am 5. Juni 2026 die Botschaft zur Änderung des Tierseuchengesetzes verabschiedet. Künftig sollen in Notsituationen auch nicht zugelassene Impfstoffe eingesetzt werden dürfen, wenn keine zugelassenen vorhanden sind.</p>` +
	`<p>Die Vernehmlassung ergab breite Zustimmung.</p>` +
	`<h2 class="Titel_d"><strong>Medienmitteilung der Kommission für Wissenschaft, Bildung und Kultur des Nationalrates vom 20.08.2026</strong></h2>` +
	`<p>Die Kommission ist auf die Vorlage eingetreten.</p>`

func TestSummaryOf(t *testing.T) {
	submitted := `<p>Der Bundesrat sei zu verpflichten, beim Erlass von Notrecht zu begründen, inwiefern der Rückgriff zulässig ist.</p>`
	committee := `<h2>Medienmitteilung der Staatspolitischen Kommission des Ständerates vom 16.01.2026</h2><p>Die Kommission hat den Entwurf mit 7 zu 6 Stimmen gutgeheissen.</p>`

	tests := []struct {
		name   string
		b      summaryBusinessDTO
		kind   votes.SummaryKind
		asked  string
		change string
		source string
	}{
		{
			name: "motion: the submitted text",
			b:    summaryBusinessDTO{BusinessType: 5, SubmittedText: `<p>Der Bundesrat wird beauftragt, X zu tun</p>`},
			kind: votes.SummaryMotion, asked: "Der Bundesrat wird beauftragt, X zu tun.",
		},
		{
			name: "postulate",
			b:    summaryBusinessDTO{BusinessType: 6, SubmittedText: `<p>Der Bundesrat wird beauftragt, zu prüfen.</p>`},
			kind: votes.SummaryPostulate, asked: "Der Bundesrat wird beauftragt, zu prüfen.",
		},
		{
			name: "Standesinitiative",
			b:    summaryBusinessDTO{BusinessType: 3, SubmittedText: `<p>Der Kanton verlangt Y.</p>`},
			kind: votes.SummaryCantonal, asked: "Der Kanton verlangt Y.",
		},
		{
			name:   "bill: the lead of the Federal Council's release, without the procedure",
			b:      summaryBusinessDTO{BusinessType: 1, InitialSituation: billSituation},
			kind:   votes.SummaryBill,
			change: "[…] Künftig sollen in Notsituationen auch nicht zugelassene Impfstoffe eingesetzt werden dürfen, wenn keine zugelassenen vorhanden sind. […]",
			source: "Medienmitteilung des Bundesrates vom 05.06.2026",
		},
		{
			// A committee's release on its draft is no answer, whatever the
			// stage: the text the initiative was filed with is.
			name: "parliamentary initiative: the submitted text, never the committee's release",
			b:    summaryBusinessDTO{BusinessType: 4, SubmittedText: submitted, InitialSituation: committee},
			kind: votes.SummaryInitiative, asked: "Der Bundesrat sei zu verpflichten, beim Erlass von Notrecht zu begründen, inwiefern der Rückgriff zulässig ist.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := summaryOf(tt.b)
			if s == nil {
				t.Fatal("no summary")
			}
			if s.Kind != tt.kind || s.Asked != tt.asked || s.Change != tt.change || s.Source != tt.source {
				t.Errorf("got %+v", *s)
			}
		})
	}
}

// No text, no card: an interpellation's questions are no demand, and a
// business whose text is not there yet has nothing to quote.
func TestSummaryOf_None(t *testing.T) {
	for name, b := range map[string]summaryBusinessDTO{
		"interpellation":    {BusinessType: 8, SubmittedText: "<p>1. Wie beurteilt der Bundesrat …?</p>"},
		"motion, no text":   {BusinessType: 5},
		"bill, no release":  {BusinessType: 1, InitialSituation: "<p>Ausgangslage ohne Medienmitteilung.</p>"},
		"bill, only a view": {BusinessType: 1, InitialSituation: `<h2>Stellungnahme des Bundesrates vom 25. Februar 2026</h2><p>Text.</p>`},
		"bill, only procedure": {BusinessType: 1, InitialSituation: `<h2>Medienmitteilung des Bundesrates vom 20.08.2026</h2>` +
			`<p><strong>Botschaft zum Voranschlag 2027</strong></p><p>Ab sofort ist das Budget auf der Webseite aufgeschaltet.</p>` +
			`<p>An seiner Sitzung vom 19. August 2026 hat der Bundesrat die Botschaft verabschiedet.</p><p>Sie besteht aus zwei Bänden.</p><p>Band 1: Bericht.</p>`},
	} {
		if s := summaryOf(b); s != nil {
			t.Errorf("%s: got %+v, want none", name, *s)
		}
	}
}

// The French and Italian feeds head their releases in their own words, and a
// committee's release before the Federal Council's is passed over.
func TestGovernmentRelease_Languages(t *testing.T) {
	for _, h := range []string{
		`<h2>Communiqué de presse de la commission des institutions politiques du Conseil des Etats du 16.01.2026</h2><p>La commission a approuvé le projet.</p><h2>Communiqué de presse du Conseil fédéral du 13.03.2026</h2><p>Avis.</p>`,
		`<h2>Comunicato stampa della commissione delle istituzioni politiche del Consiglio degli Stati del 16.01.2026</h2><p>La commissione ha approvato il progetto.</p><h2>Comunicato stampa del Consiglio federale del 13.03.2026</h2><p>Parere.</p>`,
	} {
		source, section := governmentRelease(h)
		if !strings.Contains(source, "13.03.2026") || strings.Contains(section, "commission") {
			t.Errorf("governmentRelease = %q, %q", source, section)
		}
	}
}

func TestLead(t *testing.T) {
	tests := []struct{ name, section, want string }{
		{
			name:    "the title is skipped, a bold lead is not, and its procedure goes",
			section: `<p><strong>Bundesrat will X</strong></p><p><strong>Der Bundesrat hat an seiner Sitzung vom 8. Oktober 2025 die Botschaft verabschiedet. Personen mit Schutzstatus S sollen leichteren Zugang zum Arbeitsmarkt erhalten, wenn sie eine Stelle finden.</strong></p>`,
			want:    "[…] Personen mit Schutzstatus S sollen leichteren Zugang zum Arbeitsmarkt erhalten, wenn sie eine Stelle finden.",
		},
		{
			// "am 25. Februar" is no sentence end: split there, the date's
			// first half would survive the filter on its own.
			name:    "a date stays inside its sentence",
			section: `<p><strong>T</strong></p><p>Der Bundesrat hat am 25. Februar 2026 die Botschaft zum Raumfahrtgesetz verabschiedet. Das Gesetz regelt erstmals die Anforderungen für den Betrieb von Schweizer Satelliten im Weltraum und ihre Aufsicht.</p>`,
			want:    "[…] Das Gesetz regelt erstmals die Anforderungen für den Betrieb von Schweizer Satelliten im Weltraum und ihre Aufsicht.",
		},
		{
			name: "a lead of procedure and opinion gives way to the next paragraph",
			section: `<p><strong>T</strong></p><p>Der Bundesrat hat die Botschaft zur Volksinitiative verabschiedet. Er beantragt, die Initiative abzulehnen. Sie geht aus Sicht des Bundesrates zu weit.</p>` +
				`<p>Am 11. November 2024 wurde die Initiative eingereicht. Diese fordert ein umfassendes Verbot von Tierversuchen in der Schweiz sowie von Zucht, Haltung und Handel zu diesem Zweck.</p>`,
			want: "[…] Diese fordert ein umfassendes Verbot von Tierversuchen in der Schweiz sowie von Zucht, Haltung und Handel zu diesem Zweck.",
		},
		{
			// RE2's \b would find no word boundary after "adopté".
			name:    "French: the adopted message goes, accents and all",
			section: `<p><strong>T</strong></p><p>Le Conseil fédéral a adopté le message relatif à la loi sur la protection des animaux. Les animaux de rente devront disposer de plus d'espace et d'un accès régulier à l'extérieur toute l'année.</p>`,
			want:    "[…] Les animaux de rente devront disposer de plus d'espace et d'un accès régulier à l'extérieur toute l'année.",
		},
		{
			name:    "Italian: a word containing «sito» is no web address",
			section: `<p><strong>T</strong></p><p>Ogni impianto dovrà soddisfare un requisito minimo di sicurezza e sarà controllato regolarmente dalle autorità cantonali.</p>`,
			want:    "Ogni impianto dovrà soddisfare un requisito minimo di sicurezza e sarà controllato regolarmente dalle autorità cantonali.",
		},
		{
			name:    "French: approval, opinion and publication dropped",
			section: `<p><strong>T</strong></p><p>Le 5 juin 2026, le Conseil fédéral a approuvé le message. Le Conseil fédéral estime que la mesure est nécessaire. Le texte paraîtra sur papier en septembre. Les animaux malades pourront être soignés plus rapidement et partout en Suisse en cas d'épizootie grave.</p>`,
			want:    "[…] Les animaux malades pourront être soignés plus rapidement et partout en Suisse en cas d'épizootie grave.",
		},
		{
			name:    "Italian: approval and announcement dropped",
			section: `<p><strong>T</strong></p><p>Il Consiglio federale ha approvato il messaggio. Dopo aver reso noto i valori di riferimento, presenta il disegno. In futuro le imprese svizzere potranno assumere più facilmente persone con statuto di protezione S.</p>`,
			want:    "[…] In futuro le imprese svizzere potranno assumere più facilmente persone con statuto di protezione S.",
		},
		{
			name:    "a sentence dropped between two is marked where it was",
			section: `<p><strong>T</strong></p><p>Personen mit Schutzstatus S sollen leichteren Zugang zum Arbeitsmarkt erhalten. Der Bundesrat hat dazu die Botschaft verabschiedet. Die Bewilligungspflicht entfällt.</p>`,
			want:    "Personen mit Schutzstatus S sollen leichteren Zugang zum Arbeitsmarkt erhalten. […] Die Bewilligungspflicht entfällt.",
		},
		{
			name:    "the release going on is marked at the end",
			section: `<p><strong>T</strong></p><p>Personen mit Schutzstatus S sollen leichteren Zugang zum Arbeitsmarkt erhalten, wenn sie eine Stelle in der Schweiz finden.</p><p>Weiteres.</p>`,
			want:    "Personen mit Schutzstatus S sollen leichteren Zugang zum Arbeitsmarkt erhalten, wenn sie eine Stelle in der Schweiz finden. […]",
		},
		{
			name:    "too little left: none",
			section: `<p><strong>T</strong></p><p>Der Bundesrat hat die Botschaft verabschiedet. Sie ist kurz.</p>`,
			want:    "",
		},
	}
	for _, tt := range tests {
		if got := lead(tt.section); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

func TestSentences(t *testing.T) {
	// A short word or a date at the end of a sentence still ends it: merged
	// with the procedural sentence after it, the content would go with it.
	got := sentences("Die Vorlage sieht strengere Sicherheitsanforderungen vor. Der Bundesrat hat sie am 05.06.2026. Neu gilt sie z.B. für Spitäler i.d.R. sofort.")
	want := []string{"Die Vorlage sieht strengere Sicherheitsanforderungen vor.", "Der Bundesrat hat sie am 05.06.2026.", "Neu gilt sie z.B. für Spitäler i.d.R. sofort."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("sentences = %q, want %q", got, want)
	}

	got = sentences("Gemäss Art. 33 ff. WFG gilt das, d.h. hybrider Schutz. Die 1. Säule bis 2027. Neu «sicher»? Ja, bzw. Nein.")
	want = []string{"Gemäss Art. 33 ff. WFG gilt das, d.h. hybrider Schutz.", "Die 1. Säule bis 2027.", "Neu «sicher»?", "Ja, bzw. Nein."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("sentences = %q, want %q", got, want)
	}
}

func TestPlainText(t *testing.T) {
	got := plainText(`<p>Erster&nbsp;Satz</p><ul><li>Punkt eins</li><li>Punkt zwei?</li></ul><p>Siehe ( <a href="x">23.439</a> ).</p><p>Wer aufruft,</p><p>wer verbreitet,</p><p>wird bestraft.</p>`)
	want := "Erster Satz. Punkt eins. Punkt zwei? Siehe (23.439). Wer aufruft, wer verbreitet, wird bestraft."
	if got != want {
		t.Errorf("plainText = %q, want %q", got, want)
	}
}
