package parlamentch

import (
	"strings"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Shaped like the service's InitialSituation for 23.439: the committee's press
// release on its draft, then the Federal Council's opinion on it.
const implementedSituation = `<h2 class="Titel_d"><strong>Medienmitteilung der&nbsp;Staatspolitischen Kommission des Ständerates vom 16.01.2026</strong></h2>` +
	`<p class="Standard_d">Die Kommission hat den im Rahmen der Initiative Caroni&nbsp;<a href="https://www.parlament.ch/x">23.439</a> ausgearbeiteten Gesetzesentwurf einstimmig gutgeheissen.</p>` +
	`<h2>&nbsp;</h2><p>Der Entwurf geht nun an den Bundesrat.</p>` +
	`<h2 class="Titel_d"><strong>Medienmitteilung der Staatspolitischen Kommission des Ständerates vom 20.05.2026</strong></h2>` +
	`<p>Die Kommission hat Kenntnis genommen vom Vernehmlassungsbericht.</p>` +
	`<h2 class="Titel_d"><strong>Medienmitteilung des Bundesrates vom 13.03.2026</strong></h2>` +
	`<p><strong>Bundesrat soll Anwendung von Notrecht begründen müssen</strong></p><p>Der Bundesrat unterstützt die Vorlage.</p>`

const billSituation = `<h2 class="Titel_d"><strong>Medienmitteilung des Bundesrates vom 05.06.2026</strong></h2>` +
	`<p><strong>Bundesrat will Tierseuchen besser bekämpfen</strong></p>` +
	`<p>Der Bundesrat hat die Botschaft zur Änderung des Tierseuchengesetzes verabschiedet. Sie stärkt die Prävention.</p>`

func TestSummaryOf(t *testing.T) {
	final := []votes.Vote{{Subtitle: "Schlussabstimmung"}}
	leave := []votes.Vote{{}}
	submitted := `<p>Der Bundesrat sei zu verpflichten, beim Erlass von Notrecht zu begründen, inwiefern der Rückgriff zulässig ist.</p>`

	tests := []struct {
		name   string
		b      summaryBusinessDTO
		group  []votes.Vote
		kind   votes.SummaryKind
		asked  string
		change string
		source string
	}{
		{
			name: "motion: the submitted text", group: leave,
			b:    summaryBusinessDTO{BusinessType: 5, SubmittedText: `<p>Der Bundesrat wird beauftragt, X zu tun</p>`},
			kind: votes.SummaryMotion, asked: "Der Bundesrat wird beauftragt, X zu tun.",
		},
		{
			name: "postulate", group: leave,
			b:    summaryBusinessDTO{BusinessType: 6, SubmittedText: `<p>Der Bundesrat wird beauftragt, zu prüfen.</p>`},
			kind: votes.SummaryPostulate, asked: "Der Bundesrat wird beauftragt, zu prüfen.",
		},
		{
			name: "Standesinitiative", group: leave,
			b:    summaryBusinessDTO{BusinessType: 3, SubmittedText: `<p>Der Kanton verlangt Y.</p>`},
			kind: votes.SummaryCantonal, asked: "Der Kanton verlangt Y.",
		},
		{
			name: "bill: the Federal Council's press release, headline and text", group: final,
			b:      summaryBusinessDTO{BusinessType: 1, InitialSituation: billSituation},
			kind:   votes.SummaryBill,
			change: "Bundesrat will Tierseuchen besser bekämpfen. Der Bundesrat hat die Botschaft zur Änderung des Tierseuchengesetzes verabschiedet. Sie stärkt die Prävention.",
			source: "Medienmitteilung des Bundesrates vom 05.06.2026",
		},
		{
			name: "initiative, whether to pursue it: the demand alone", group: leave,
			b:    summaryBusinessDTO{BusinessType: 4, SubmittedText: submitted, InitialSituation: implementedSituation},
			kind: votes.SummaryInitiative, asked: "Der Bundesrat sei zu verpflichten, beim Erlass von Notrecht zu begründen, inwiefern der Rückgriff zulässig ist.",
		},
		{
			// The first committee release, with the paragraph after an empty
			// heading, and not the later consultation report or the Federal
			// Council's opinion.
			name: "initiative at its final vote: the demand and the draft", group: final,
			b:      summaryBusinessDTO{BusinessType: 4, SubmittedText: submitted, InitialSituation: implementedSituation},
			kind:   votes.SummaryImplemented,
			asked:  "Der Bundesrat sei zu verpflichten, beim Erlass von Notrecht zu begründen, inwiefern der Rückgriff zulässig ist.",
			change: "Die Kommission hat den im Rahmen der Initiative Caroni 23.439 ausgearbeiteten Gesetzesentwurf einstimmig gutgeheissen. Der Entwurf geht nun an den Bundesrat.",
			source: "Medienmitteilung der Staatspolitischen Kommission des Ständerates vom 16.01.2026",
		},
		{
			name: "initiative at its final vote without a committee release: the demand alone", group: final,
			b:    summaryBusinessDTO{BusinessType: 4, SubmittedText: submitted},
			kind: votes.SummaryInitiative, asked: "Der Bundesrat sei zu verpflichten, beim Erlass von Notrecht zu begründen, inwiefern der Rückgriff zulässig ist.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := summaryOf(tt.b, tt.group)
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
	} {
		if s := summaryOf(b, []votes.Vote{{}}); s != nil {
			t.Errorf("%s: got %+v, want none", name, *s)
		}
	}
}

// The French and Italian feeds head their releases in their own words.
func TestPressRelease_Languages(t *testing.T) {
	for _, h := range []string{
		`<h2>Communiqué de presse de la commission des institutions politiques du Conseil des Etats du 16.01.2026</h2><p>La commission a approuvé le projet.</p><h2>Communiqué de presse du Conseil fédéral du 13.03.2026</h2><p>Avis.</p>`,
		`<h2>Comunicato stampa della commissione delle istituzioni politiche del Consiglio degli Stati del 16.01.2026</h2><p>La commissione ha approvato il progetto.</p><h2>Comunicato stampa del Consiglio federale del 13.03.2026</h2><p>Parere.</p>`,
	} {
		source, text := pressRelease(h, isCommitteeRelease)
		if !strings.Contains(source, "16.01.2026") || !strings.Contains(text, "progetto") && !strings.Contains(text, "projet") {
			t.Errorf("committee release: %q, %q", source, text)
		}
		source, _ = pressRelease(h, isGovernmentRelease)
		if !strings.Contains(source, "13.03.2026") {
			t.Errorf("government release: %q", source)
		}
	}
}

func TestPlainText(t *testing.T) {
	got := plainText(`<p>Erster&nbsp;Satz</p><ul><li>Punkt eins</li><li>Punkt zwei?</li></ul><p>Siehe ( <a href="x">23.439</a> ).</p><p>Wer aufruft,</p><p>wer verbreitet,</p><p>wird bestraft.</p>`)
	want := "Erster Satz. Punkt eins. Punkt zwei? Siehe (23.439). Wer aufruft, wer verbreitet, wird bestraft."
	if got != want {
		t.Errorf("plainText = %q, want %q", got, want)
	}
}
