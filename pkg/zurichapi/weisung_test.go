package zurichapi

import (
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Three recorded Weisungen: one quoted from its section on the purpose, one
// whose PDF gives its glyphs no widths, and one without such a section, quoted
// from the motion. Each quote was read against the PDF by pdftotext.
func TestSummary_RecordedWeisungen(t *testing.T) {
	tests := []struct{ grNr, change, source string }{
		{"2026/117", "Mit vorliegendem Beschluss beantragt der Stadtrat dem Gemeinderat für die Neuorganisation einer flächendeckenden Textilsammlung neue einmalige Ausgaben von Fr. 3 844 000.–. Der Stadtratsbeschluss (STRB) Nr. 2147/2025, in dem der Stadtrat irrtümlich neue einmalige Ausgaben von Fr. 1 936 000.– für die definitive Einführung der Textilsammlung bewilligte, und die Verfügung Nr. 2025-TED-ZH-543 der Vorsteherin des Tiefbau- und Entsorgungsdepartements für die Übergangslösung der Textilsammlung im Jahr 2026 werden aufgehoben.", "Weisung des Stadtrats vom 18. März 2026"},
		{"2025/611", "Dem Gemeinderat wird eine Mutation der Stadtkreisgrenze zwischen Zürich Hottingen, Kreis 7, und Zürich Riesbach, Kreis 8, bestehend aus einem 4 m² grossen Grundstück gemäss dem Plan «Mutationsvorschlag Nr. 37151» vom 25. August 2025 beantragt (Beilage).", "Weisung des Stadtrats vom 17. Dezember 2025"},
		{"2026/186", "Unter Ausschluss des Referendums: Die Globalbudget-Jahresrechnung der AOZ für das Jahr 2025 wird genehmigt.", "Weisung des Stadtrats vom 15. April 2026"},
	}
	for _, tc := range tests {
		t.Run(tc.grNr, func(t *testing.T) {
			c, _ := recordedClient(t)
			s, err := c.Summary(voteOn(tc.grNr))
			if err != nil {
				t.Fatalf("Summary: %v", err)
			}
			want := votes.Summary{Kind: votes.SummaryBill, Change: tc.change, Source: tc.source, Site: gemeinderatSite}
			if s == nil || *s != want {
				t.Errorf("Summary =\n%+v\nwant\n%+v", s, want)
			}
		})
	}
}

func TestWeisungFile(t *testing.T) {
	doc := func(title, id string) parisDocument {
		d := parisDocument{Titel: title}
		d.File.ID = id
		return d
	}
	steps := []processStep{
		{Name: "Kommission, Antrag", Docs: []parisDocument{doc("2026_0042 Antrag SK", "a")}},
		{Name: "Stadtrat, Weisung", Docs: []parisDocument{
			doc("2026_0042 Weisung Beilage 1", "b"), doc("2025_0042 Weisung", "c"), doc("2026_0420 Weisung", "d"), doc("2026_0042 Weisung", "e")}},
	}
	if got := weisungFile("2026/42", steps); got != "e" {
		t.Errorf("weisungFile = %q, want the Weisung itself, e", got)
	}
	if got := weisungFile("2026/43", steps); got != "" {
		t.Errorf("weisungFile = %q for a business without one", got)
	}
}

// at sets lines in a Weisung's 11 pt.
func at(size float64, texts ...string) []protocolLine {
	var out []protocolLine
	for _, s := range texts {
		out = append(out, protocolLine{text: s, size: size})
	}
	return out
}

func TestWeisungDate(t *testing.T) {
	lines := at(11, weisungHead, "vom 3. Juni 2026", "GR Nr. 2026/254")
	if got := weisungDate(lines, "2026/254"); got != "3. Juni 2026" {
		t.Errorf("weisungDate = %q", got)
	}
	if got := weisungDate(lines, "2026/255"); got != "" {
		t.Errorf("weisungDate = %q for another business's Weisung", got)
	}
}

func TestPurposeOf(t *testing.T) {
	join := func(parts ...[]protocolLine) (out []protocolLine) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	tests := []struct {
		name  string
		lines []protocolLine
		want  string
	}{
		{"over a page break", at(11, "1. Zweck der Vorlage", "Die Schule wird", "2/5", "erweitert.", "2. Ausgangslage", "Seit 1980 steht sie."), "Die Schule wird erweitert."},
		{"a date at a line's start", at(11, "1. Zweck der Vorlage", "Die Beiträge werden per", "2. Januar 2027 erhöht.", "2. Ausgangslage"), "Die Beiträge werden per 2. Januar 2027 erhöht."},
		{"Roman numerals", at(11, "I. Zweck der Vorlage und Zusammenfassung", "Die Verordnung wird erlassen.", "II. Ausgangslage", "1. Bund"), "Die Verordnung wird erlassen."},
		{"headings without a full stop", at(11, "1 Zweck der Vorlage", "Die Schule wird erweitert.", "2 Millionen Franken werden dafür bewilligt.", "2 Ausgangslage"), ""},
		{"a next heading inside a sentence", at(11, "1. Zweck der Vorlage", "Die Beiträge gemäss Ziffer", "2. Absatz werden erhöht.", "2. Ausgangslage"), ""},
		{"background first", at(11, "1. Ausgangslage und Zweck der Vorlage", "Seit 1980 steht die Schule.", "2. Projekt"), ""},
		{"a table", join(at(11, "1. Zweck der Vorlage", "Beantragt werden:"), at(9.1, "Total 11 415 200"), at(11, "2. Ausgangslage")), ""},
		{"a raised digit", join(at(11, "1. Zweck der Vorlage", "Gemietet werden 203 m"), at(7, "2"), at(11, "Fläche.", "2. Ausgangslage")), ""},
		{"a numbered list", at(11, "1. Zweck der Vorlage", "Die Vorlage hat zwei Ziele.", "1. Mehr Platz.", "2. Weniger Lärm.", "2. Ausgangslage"), ""},
		{"no next section", at(11, "1. Zweck der Vorlage", "Die Schule wird erweitert."), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := purposeOf(tc.lines); got != tc.want {
				t.Errorf("purposeOf = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMotionOf(t *testing.T) {
	motion := func(texts ...string) []protocolLine {
		out := at(11, "Dem Gemeinderat wird beantragt:")
		out = append(out, at(11, texts...)...)
		return append(out, at(11, "Die Berichterstattung im Gemeinderat ist dem Vorsteher", "übertragen.", "Im Namen des Stadtrats")...)
	}
	tests := []struct {
		name  string
		lines []protocolLine
		want  string
	}{
		{"decisions over a page break", motion("1. Die Parzelle wird", "4/4", "veräussert.", "2. Der Stadtrat setzt die Änderung in Kraft."), "1. Die Parzelle wird veräussert. 2. Der Stadtrat setzt die Änderung in Kraft."},
		{"a report and its write-off", motion("Unter Ausschluss des Referendums:", "1. Vom Bericht vom", "11. März 2026 wird Kenntnis genommen.", "2. Das Postulat GR Nr. 2022/1 wird als erledigt abge-", "schrieben."), ""},
		{"a write-off beside a decision", motion("1. Die Verordnung wird erlassen.", "2. Die Motion GR Nr. 2022/1 wird abgeschrieben."), "1. Die Verordnung wird erlassen. 2. Die Motion GR Nr. 2022/1 wird abgeschrieben."},
		{"a table", append(at(11, "Dem Gemeinderat wird beantragt:", "Bewilligt werden:"), append(at(9.1, "Total 5"), at(11, "Im Namen des Stadtrats")...)...), ""},
		{"no motion", at(11, "Im Namen des Stadtrats"), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := motionOf(tc.lines); got != tc.want {
				t.Errorf("motionOf = %q, want %q", got, tc.want)
			}
		})
	}
}
