package zurichapi

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

func TestJoinLines(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		want  string
	}{
		{"a word broken at the line's end", []string{"künftig syste-", "matischer erfassen"}, "künftig systematischer erfassen"},
		{"a compound broken at its hyphen", []string{"die Stadtrat-", "Weisung"}, "die Stadtrat-Weisung"},
		{"an elision before a conjunction", []string{"Beratungs-", "und Schutzangebote"}, "Beratungs- und Schutzangebote"},
		{"an elision before a lower-case conjunction and a comma", []string{"Präventions-", "oder, Schutz"}, "Präventions- oder, Schutz"},
		{"a range broken after its hyphen", []string{"BZO-Revision 2026-", "2028 in"}, "BZO-Revision 2026-2028 in"},
		{"a range broken after its dash", []string{"die Jahre 2027–", "2030 ein"}, "die Jahre 2027–2030 ein"},
		{"an amount's dash is no range", []string{"von Fr. 900.–", "2027 und"}, "von Fr. 900.– 2027 und"},
		{"a dash between words is no hyphen", []string{"Ziel –", "mehr Bäume"}, "Ziel – mehr Bäume"},
		{"a word broken before what reads as a conjunction", []string{"so-", "wie die nächsten Schritte"}, "sowie die nächsten Schritte"},
		{"a compound after an acronym", []string{"IT-", "gestützte Angebote"}, "IT-gestützte Angebote"},
		{"an elision after an acronym", []string{"ICT-", "und Telefoniekosten"}, "ICT- und Telefoniekosten"},
		{"a hyphen after a bracket", []string{"(weiter-)", "entwickelt"}, "(weiter-) entwickelt"},
		{"plain lines", []string{"Der Stadtrat wird", " aufgefordert,  zu prüfen"}, "Der Stadtrat wird aufgefordert, zu prüfen"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := joinLines(tc.lines); got != tc.want {
				t.Errorf("joinLines(%q) = %q, want %q", tc.lines, got, tc.want)
			}
		})
	}
}

func TestHeaderFirst(t *testing.T) {
	in := []byte("\n%PDF-1.7\n%âãÏÓ\n1 0 obj")
	got := headerFirst(in)
	if !bytes.HasPrefix(got, []byte("%PDF-1.7\n")) || len(got) != len(in) {
		t.Fatalf("headerFirst = %q", got)
	}
	// Every byte after the header line keeps its offset.
	if i := bytes.Index(in, []byte("1 0 obj")); !bytes.Equal(got[i:], in[i:]) {
		t.Errorf("offsets moved: %q", got)
	}
	for _, keep := range [][]byte{[]byte("%PDF-1.7\nx"), []byte("junk%PDF-1.7\nx")} {
		if got := headerFirst(keep); !bytes.Equal(got, keep) {
			t.Errorf("headerFirst(%q) = %q, want it unchanged", keep, got)
		}
	}
}

func TestFiledAs(t *testing.T) {
	tests := []struct {
		intro, art string
		want       bool
	}{
		{"Von Nina Eggenschwiler (SP) ist am 4. November 2026 folgendes Postulat eingereicht worden:", "Postulat", true},
		{"Von der SVP-Fraktion ist am 4. November 2026 folgende Motion eingereicht worden:", "Motion", true},
		{"… ist am 4. November 2026 folgendes dringliches Postulat eingereicht worden:", "Postulat", true},
		{"… ist am 4. November 2026 folgendes Postulat eingereicht worden:", "Motion", false},
		{"… ist am 4. November 2026 folgende Schriftliche Anfrage eingereicht worden:", "Postulat", false},
	}
	for _, tc := range tests {
		if got := filedAs(tc.intro, tc.art); got != tc.want {
			t.Errorf("filedAs(%q, %q) = %v, want %v", tc.intro, tc.art, got, tc.want)
		}
	}
}

func TestParseProtocols(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "summary", "sitzungen_2026-11-11.xml"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseProtocols(body)
	if err != nil {
		t.Fatal(err)
	}
	// Both sittings of the day, the Beschlussprotokolle first; agenda
	// documents and protocol extracts of single businesses are left out.
	want := []string{
		"f5fb2454b5f94be2ac561a6515675165-332", "1b855b648f6a4892a8c721d4a5d17d42-332",
		"b56c3e77bb524cd5a1afc079aa2af8fe-332", "3737f79875aa4dd1a78630d4ac58b154-332",
	}
	if len(got) != len(want) {
		t.Fatalf("parseProtocols = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("parseProtocols[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// recordedPARIS serves the recorded PARIS responses under testdata/summary,
// as gemeinderat-zuerich.ch answers them: a Geschäft by its GR number, the
// sittings of a day, a document by its File ID. Anything else is a 404, so a
// test that asks for a document it did not record fails.
type recordedPARIS struct {
	t        *testing.T
	requests []string
}

var reSittingDay = regexp.MustCompile(`sitzungsdatum_start >= "(\d{4}-\d{2}-\d{2})`)

func (p *recordedPARIS) RoundTrip(r *http.Request) (*http.Response, error) {
	p.requests = append(p.requests, r.URL.String())
	q, _ := url.QueryUnescape(r.URL.Query().Get("q"))
	var name string
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/geschaeft/"):
		if m := regexp.MustCompile(`grnr adj "(\d{4})/(\d+)"`).FindStringSubmatch(q); m != nil {
			name = "geschaeft_" + m[1] + "_" + m[2] + ".xml"
		}
	case strings.HasPrefix(r.URL.Path, "/api/sitzung/"):
		if m := reSittingDay.FindStringSubmatch(q); m != nil {
			name = "sitzungen_" + m[1] + ".xml"
		}
	case strings.HasPrefix(r.URL.Path, "/dokumente/"):
		name = "protocol_" + strings.TrimPrefix(r.URL.Path, "/dokumente/") + ".pdf"
	}
	body, err := os.ReadFile(filepath.Join("testdata", "summary", name))
	if strings.HasPrefix(name, "protocol_") && err != nil {
		body, err = os.ReadFile(filepath.Join("testdata", "summary", "weisung_"+strings.TrimPrefix(name, "protocol_")))
	}
	if name == "" || err != nil {
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not recorded")), Request: r}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func recordedClient(t *testing.T) (*Client, *recordedPARIS) {
	p := &recordedPARIS{t: t}
	c := NewClient()
	c.backoffs = nil
	c.httpClient = &http.Client{Transport: p}
	return c, p
}

func voteOn(grNr string) []votes.Vote {
	return []votes.Vote{{Jurisdiction: JurisdictionKey, Affair: votes.Affair{Number: grNr}}}
}

// Each recorded business is filed a way the Gemeinderat's protocols reprint
// them: a plain Postulat, a Motion whose umlauts the PDF draws as a letter and
// a combining mark, a demand with a dash list running over a page break, and
// one listed only in the protocol of the day's second sitting. Each quote was
// read against the protocol by pdftotext.
func TestSummary_RecordedProtocols(t *testing.T) {
	tests := []struct {
		grNr      string
		kind      votes.SummaryKind
		want      string
		protocols int // protocol PDFs read to find the entry
	}{
		{"2025/555", votes.SummaryMotion, "Der Stadtrat wird beauftragt, eine Weisung vorzulegen, mit der die Verordnung über den Vollzug des Gesetzes über die Zusatzleistungen zur eidgenössischen Alters-, Hinterlassenen- und Invalidenversicherung und die Gewährung von Gemeindezuschüssen (Zusatzleistungsverordnung, AS 831.110) geändert wird, dass für die Anspruchsberechtigung für die Gemeindezuschüsse auf jegliche Karenzfristen verzichtet wird.", 1},
		{"2025/399", votes.SummaryPostulate, "Der Stadtrat wird aufgefordert zu prüfen, wie die Stadt Zürich für die Bevölkerung – insbesondere für Jugendliche und Menschen mit geringem Einkommen sowie auch für das Gewerbe – eine Auswahl an Open-Source-Software zusammenstellen und als Alternative zu gebräuchlicher, kostenpflichtig lizenzierter, d. h. proprietärer Software auf einer kuratierten städtischen Website verlinken und bekannt machen kann. Nach Möglichkeit soll dafür auch eine Zusammenarbeit mit Hochschulen und/oder anderen Gemeinwesen angestrebt werden.", 1},
		{"2025/400", votes.SummaryPostulate, "Der Stadtrat wird beauftragt, zu prüfen und zu berichten, wie städtische Bauprojekte in Zukunft transparent budgetiert sowie nach vordefinierten Prioritäten gesteuert werden können. Konkret soll der Stadtrat darlegen, wie folgende Punkte umgesetzt werden können: – Variantenpflicht: Beim Projektierungskredit sind mindestens zwei Varianten vollständig und detailliert kalkuliert vorzulegen (minimal / maximal). – Die inhaltlichen Unterschiede zwischen den jeweiligen Varianten sollen klar definiert, sauber kalkuliert und nach Wichtigkeit priorisiert (Priorität 1, 2 und 3) werden. – Die Risikobudgets (für Teuerung, Geologie, Änderung der regulatorischen Rahmenbedingungen) sind bereits zum Zeitpunkt der Vorlage der Varianten und ihren Kosten separat auszuweisen und von den Baukosten zu trennen. – Die Kosten der Variante «maximal» (inkl. Risikobudget) stellen das Kostendach des Gesamtprojekts dar. – Sollte das Kostendach aus unvorhersehbaren Ereignissen, die auch nicht im Rahmen des Risikobudgets berücksichtigt wurden, überschritten werden, ist dem Gemeinderat ein neuer Kredit zu beantragen. Der Gemeinderat entscheidet diesfalls auf Grundlage der ursprünglichen Priorisierung (Priorität 1, 2 und 3), für welche Anforderungen zusätzliches Budget gesprochen wird.", 1},
		{"2026/625", votes.SummaryPostulate, "Der Stadtrat wird aufgefordert zu prüfen, wie im Kreis 11 – insbesondere in den stark wachsenden Quartieren Seebach und Affoltern und auch am Stadtrand – gezielt Begegnungsorte mit kostengünstigen und vielfältigen Gastro- und Konsumationsangeboten, sowie Treffpunkte ohne Konsumationszwang gefördert werden können. Dabei sind erweiterte Öffnungszeiten am Abend und an Wochenenden für eine breite Bevölkerungsschicht und Familien mit Kindern anzustreben. Insbesondere ist auch zu prüfen, wie die Angebote und Betriebszeiten der bestehenden Gemeinschaftszentren (GZ) bedürfnisgerecht ausgebaut werden können und bestehende und neu zu erwerbende städtische Liegenschaften dafür genutzt werden können.", 1},
		{"2026/634", votes.SummaryPostulate, "Der Stadtrat wird aufgefordert zu prüfen, mit welchen Massnahmen sichergestellt werden kann, dass öffentliche Gelder, die der DEBAG mitunter in Form jährlich wiederkehrender Entgelte für Leistungsaufträge zufliessen, weder direkt noch indirekt an die übrigen Aktionär*innen der DEBAG fliessen. Ein besonderes Augenmerk ist hierbei auf indirekte finanzielle Vorteile zu richten, welche bei einem allfälligen resultierenden Liquidationserlös oder auch bei der Veräusserung von Aktienanteilen entstehen können.", 2},
	}
	for _, tc := range tests {
		t.Run(tc.grNr, func(t *testing.T) {
			c, p := recordedClient(t)
			s, err := c.Summary(voteOn(tc.grNr))
			if err != nil {
				t.Fatalf("Summary: %v", err)
			}
			if s == nil {
				t.Fatal("no summary")
			}
			if err := s.Validate(); err != nil {
				t.Errorf("Validate: %v", err)
			}
			if s.Kind != tc.kind || s.Site != gemeinderatSite || s.Change != "" || s.Source != "" || s.ChangeRequested {
				t.Errorf("summary = kind %d, site %q, change %q, source %q, change requested %t", s.Kind, s.Site, s.Change, s.Source, s.ChangeRequested)
			}
			if s.Asked != tc.want {
				t.Errorf("Asked =\n%s\nwant\n%s", s.Asked, tc.want)
			}
			read := 0
			for _, r := range p.requests {
				if strings.Contains(r, "/dokumente/") {
					read++
				}
			}
			if read != tc.protocols {
				t.Errorf("read %d protocols, want %d: %q", read, tc.protocols, p.requests)
			}
		})
	}
}

// A business gets no card, and no error, where the card would have to guess.
func TestSummary_NoCard(t *testing.T) {
	tests := []struct {
		name, grNr string
		requests   int
	}{
		// The protocol prints its list with a symbol font's bullet, which the
		// PDF maps to a code point that says nothing of its shape.
		{"an unknown symbol in the demand", "2025/396", 3},
		// A Weisung that hands on a foundation's annual report, for the
		// Gemeinderat to take note of.
		{"a Weisung that only takes note", "2026/255", 2},
		// PARIS cannot be reached: an error, which the post survives (see
		// voteposting.attachSummaries).
		{"PARIS unreachable", "2026/9999", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, p := recordedClient(t)
			s, err := c.Summary(voteOn(tc.grNr))
			if s != nil {
				t.Errorf("Summary = %+v, want none", s)
			}
			if tc.grNr == "2026/9999" {
				if err == nil {
					t.Error("want the failure reported")
				}
			} else if err != nil {
				t.Errorf("Summary: %v", err)
			}
			if len(p.requests) != tc.requests {
				t.Errorf("%d requests, want %d: %q", len(p.requests), tc.requests, p.requests)
			}
		})
	}
}

func TestFiledDemand_OtherEntries(t *testing.T) {
	line := func(size float64, text string) protocolLine { return protocolLine{text: text, size: size} }
	entry := []protocolLine{
		line(11, "888. 2026/601"),
		line(11, "Postulat von Nina Eggenschwiler (SP) vom 04.11.2026:"),
		line(11, "Systematischere Erfassung"),
		line(11, "Von Nina Eggenschwiler (SP) ist am 4. November 2026 folgen-"),
		line(11, "des Postulat eingereicht worden:"),
		line(9.1, "Der Stadtrat wird aufgefordert zu prüfen, wie die Stadt syste-"),
		line(9.1, "matischer erfassen kann."),
		line(9.1, "Begründung:"),
		line(9.1, "Weil."),
		line(11, "Mitteilung an den Stadtrat"),
	}
	if got, found := filedDemand(entry, "888", "2026/601", "Postulat"); !found || got != "Der Stadtrat wird aufgefordert zu prüfen, wie die Stadt systematischer erfassen kann." {
		t.Errorf("filedDemand = %q, %v", got, found)
	}
	if _, found := filedDemand(entry, "889", "2026/601", "Postulat"); found {
		t.Error("an entry under another Beschluss number was taken")
	}
	if got, found := filedDemand(entry, "888", "2026/601", "Motion"); !found || got != "" {
		t.Errorf("a Postulat read as a Motion: %q, %v", got, found)
	}
	// Without its reasons the cut would run on into the next entry's.
	noReasons := append(append([]protocolLine(nil), entry[:7]...), line(11, "Mitteilung an den Stadtrat"))
	noReasons = append(noReasons, entry...)
	noReasons[8].text = "889. 2026/602"
	if got, found := filedDemand(noReasons, "888", "2026/601", "Postulat"); !found || got != "" {
		t.Errorf("a reprint without reasons was cut: %q, %v", got, found)
	}
	unsure := append([]protocolLine(nil), entry...)
	unsure[6].unsure = true
	if got, _ := filedDemand(unsure, "888", "2026/601", "Postulat"); got != "" {
		t.Errorf("an unsure line was quoted: %q", got)
	}
	// The raised digit of "203 m²", read as a line of its own.
	raised := append([]protocolLine(nil), entry...)
	raised[6] = line(6, "2")
	if got, _ := filedDemand(raised, "888", "2026/601", "Postulat"); got != "" {
		t.Errorf("a raised digit was quoted on its own line: %q", got)
	}
}

func TestPageLines(t *testing.T) {
	// glyphs sets text on one baseline from x on, each glyph width wide, a
	// space glyph between words, and the newline glyph the reader closes a
	// run with. A glyph without a width is placed as the reader places one,
	// within a fraction of a point of the one before.
	end := func(y, x float64) pdf.Text { return pdf.Text{S: "\n", X: x, Y: y, FontSize: 9.1} }
	glyphs := func(y, x float64, text string, width float64) []pdf.Text {
		var out []pdf.Text
		for _, r := range text {
			out = append(out, pdf.Text{S: string(r), X: x, Y: y, W: width, FontSize: 9.1})
			x += max(width, 0.01)
		}
		return append(out, end(y, x))
	}
	var page []pdf.Text
	page = append(page, glyphs(800, 100, "20. Sitzung vom 4. November 2026", 5)...) // running head
	page = append(page, glyphs(700, 100, "Der Stadtrat wird", 5)...)
	page = append(page, glyphs(690, 100, "Anmeldungen und", 0)...) // no widths: every glyph in one spot
	// "für" as the PDF draws it: u and a combining diaeresis, neither with
	// a width, then a space glyph.
	page = append(page,
		pdf.Text{S: "f", X: 100, Y: 680, W: 2.5, FontSize: 9.1},
		pdf.Text{S: "u", X: 102.5, Y: 680, W: 0, FontSize: 9.1},
		pdf.Text{S: "\u0308", X: 102.5, Y: 680, W: 0, FontSize: 9.1},
		pdf.Text{S: "r", X: 108, Y: 680, W: 3, FontSize: 9.1},
		pdf.Text{S: " ", X: 111, Y: 680, W: 2.5, FontSize: 9.1},
		pdf.Text{S: "a", X: 113.5, Y: 680, W: 5, FontSize: 9.1}, end(680, 118.5),
	)
	page = append(page, pdf.Text{S: symbolDash, X: 100, Y: 670, W: 0, FontSize: 9.1}, end(670, 100))
	page = append(page, glyphs(670, 110, "Variantenpflicht", 5)...)
	page = append(page, pdf.Text{S: "\uf0b7", X: 100, Y: 660, W: 5, FontSize: 9.1}, end(660, 105)) // a bullet of unknown shape
	page = append(page, glyphs(660, 110, "Punkt", 5)...)
	// The empty glyph the reader decodes after a dash goes; a character it
	// could not decode, drawn with a width, makes the line unsure.
	page = append(page, glyphs(650, 100, "2027–", 5)...)
	page = append(page, pdf.Text{S: "\ufffd", X: 125, Y: 650, W: 0, FontSize: 9.1})
	page = append(page, glyphs(650, 125, "2030", 5)...)
	page = append(page, glyphs(640, 100, "Stauffacherbr", 5)...)
	page = append(page, pdf.Text{S: "\ufffd", X: 165, Y: 640, W: 5, FontSize: 9.1})
	page = append(page, glyphs(640, 170, "cke", 5)...)
	// A justified line: the reader leaves out the word spacing at the run's
	// one space, so the run seems to end at 150 where the page has 152, and
	// the full stop drawn next seems to stand off. Set tight instead, the run
	// seems to reach past the next one's start.
	page = append(page, glyphs(630, 100, "einzelne PG", 5)...)
	page = append(page, glyphs(630, 158, ". Sie", 5)...)
	page = append(page, glyphs(620, 100, "per Ende ", 5)...)
	page = append(page, glyphs(620, 139, "April", 5)...)
	// A word gap drawn as a jump, between two runs and inside one.
	page = append(page, glyphs(610, 100, "GR", 5)...)
	page = append(page, glyphs(610, 113, "Nr.", 5)...)
	page = append(page, glyphs(600, 100, "2.", 5)[:2]...)
	page = append(page, glyphs(600, 113, "Ziel", 5)...)
	page = append(page, glyphs(40, 300, "584", 5)...) // page number

	want := []protocolLine{
		{text: "Der Stadtrat wird", size: 9.1},
		{text: "Anmeldungen und", size: 9.1},
		{text: "für a", size: 9.1},
		{text: "– Variantenpflicht", size: 9.1},
		{text: "\uf0b7 Punkt", size: 9.1, unsure: true},
		{text: "2027–2030", size: 9.1},
		{text: "Stauffacherbr\ufffdcke", size: 9.1, unsure: true},
		{text: "einzelne PG. Sie", size: 9.1},
		{text: "per Ende April", size: 9.1},
		{text: "GR Nr.", size: 9.1},
		{text: "2. Ziel", size: 9.1},
	}
	got := pageLines(page)
	if len(got) != len(want) {
		t.Fatalf("pageLines = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Runs set where the page puts them, 10 pt, each glyph 5 pt wide. The reader
// leaves out the word spacing at every space, so after a run holding spaces a
// distance may be drift or a gap.
func TestPageLines_Runs(t *testing.T) {
	type run struct {
		x    float64
		text string
	}
	line := func(closed bool, runs ...run) []protocolLine {
		var page []pdf.Text
		for _, r := range runs {
			x := r.x
			for _, c := range r.text {
				page = append(page, pdf.Text{S: string(c), X: x, Y: 700, W: 5, FontSize: 10})
				x += 5
			}
			if closed {
				page = append(page, pdf.Text{S: "\n", X: x, Y: 700, FontSize: 10})
			}
		}
		return pageLines(page)
	}
	tests := []struct {
		name   string
		closed bool
		runs   []run
		want   protocolLine
	}{
		{"a word running on after word spacing", true, []run{{100, "an der Schu"}, {156.5, "le"}}, protocolLine{text: "an der Schule", size: 10}},
		{"more than word spacing", true, []run{{100, "der Orte"}, {165, "der Stadt"}}, protocolLine{text: "der Orte der Stadt", size: 10}},
		{"either", true, []run{{100, "der Stadtrat"}, {162.5, "wird"}}, protocolLine{text: "der Stadtratwird", size: 10, unsure: true}},
		{"a sentence's end", true, []run{{100, "es ist so."}, {152.5, "Nun"}}, protocolLine{text: "es ist so. Nun", size: 10}},
		{"drawn out of order, unclosed", false, []run{{170, "wird."}, {100, "Der Stadtrat "}}, protocolLine{text: "Der Stadtrat wird.", size: 10}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := line(tc.closed, tc.runs...); len(got) != 1 || got[0] != tc.want {
				t.Errorf("pageLines = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The history of 2026/371: a change moved on 2 September, the vote
// postponed and taken on 25 November.
func TestChangeRequested(t *testing.T) {
	steps := func(names ...string) []processStep {
		days := []string{"2026-07-08", "2026-08-26", "2026-09-02", "2026-11-25"}
		var out []processStep
		for i, n := range names {
			s := processStep{Name: n}
			s.Datum.Start = days[i] + "T00:00:00.000"
			out = append(out, s)
		}
		return out
	}
	requested := steps("Eingang, Frist 3 Monate", "Stadtrat, Entgegennahme", "Textänderung, beantragt", "Überweisung, Frist 24 Monate")
	plain := steps("Eingang, Frist 3 Monate", "Stadtrat, Entgegennahme", "Ablehnung, beantragt", "Überweisung mit Textänderung, Frist 24 Monate")
	tests := []struct {
		name  string
		steps []processStep
		vote  time.Time
		want  bool
	}{
		{"moved in an earlier sitting", requested, day(2026, 11, 25), true},
		{"moved in the sitting of the vote", requested, day(2026, 9, 2), false},
		{"no date to compare with", requested, time.Time{}, false},
		{"only the result names a Textänderung", plain, day(2026, 12, 2), false},
	}
	for _, tc := range tests {
		if got := changeRequested(tc.steps, tc.vote); got != tc.want {
			t.Errorf("%s: changeRequested = %t, want %t", tc.name, got, tc.want)
		}
	}
}
