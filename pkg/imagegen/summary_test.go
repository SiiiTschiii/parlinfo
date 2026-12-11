package imagegen

import (
	"strings"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/voteposting/testfixtures"
	"github.com/siiitschiii/parlinfo/pkg/votes"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
)

func withSummary(group []votes.Vote, s votes.Summary) []votes.Vote {
	out := append([]votes.Vote(nil), group...)
	for i := range out {
		out[i].Affair.Summary = &s
	}
	return out
}

// The summary card comes second, straight after the title card, and pushes the
// status card and the result cards one further down.
func TestCarouselCards_SummarySecond(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	motion := votes.Summary{Kind: votes.SummaryMotion, Asked: "Der Bundesrat wird beauftragt, etwas zu tun."}

	lone := withSummary(testfixtures.SingleVoteAngenommen(), motion)
	cards := carouselCards(lone, SelectColor(lone[0].Jurisdiction, lone[0].Affair.Number), fonts)
	if i := SummaryCardIndex(lone); i < 0 || i >= len(cards) || cards[i].name != "summary card" {
		t.Fatalf("lone vote: SummaryCardIndex = %d, cards %v", i, cardNames(cards))
	}
	if got := SummaryCardIndex(testfixtures.SingleVoteAngenommen()); got != -1 {
		t.Errorf("no summary: SummaryCardIndex = %d, want -1", got)
	}

	multi := withSummary(testfixtures.MultiVoteGroup(), motion)
	cards = carouselCards(multi, SelectColor(multi[0].Jurisdiction, multi[0].Affair.Number), fonts)
	if cards[1].name != "summary card" {
		t.Fatalf("multi-vote: second card is not the summary: %v", cardNames(cards))
	}
	for i := range multi {
		if got := cards[ResultCardIndex(multi, i)].name; !strings.HasPrefix(got, "result card") {
			t.Errorf("ResultCardIndex(%d) points at %q: %v", i, got, cardNames(cards))
		}
	}
}

// The status card, where there is one, follows the summary card, and the
// thread finds it there.
func TestStatusCardIndex(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	group := testfixtures.ProcessNationalratMotion()
	if got := StatusCardIndex(group); got != 1 {
		t.Fatalf("without a summary: StatusCardIndex = %d, want 1", got)
	}
	group = withSummary(group, votes.Summary{Kind: votes.SummaryPostulate, Asked: "Der Bundesrat wird beauftragt, zu prüfen."})
	i := StatusCardIndex(group)
	cards := carouselCards(group, SelectColor(group[0].Jurisdiction, group[0].Affair.Number), fonts)
	if i != 2 || cards[i].name != "status card" {
		t.Fatalf("with a summary: StatusCardIndex = %d, cards %v", i, cardNames(cards))
	}
	if got := StatusCardIndex(testfixtures.SingleVoteAngenommen()); got != -1 {
		t.Errorf("no process: StatusCardIndex = %d, want -1", got)
	}
}

func cardNames(cards []card) []string {
	var out []string
	for _, c := range cards {
		out = append(out, c.name)
	}
	return out
}

// A text that fits is set whole, at the largest size it fits at.
func TestFitSummary_ShortTextWholeAndLarge(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	text := "Der Bundesrat wird beauftragt, die gesetzlichen Grundlagen so anzupassen, dass X möglich wird."
	sl, err := fitSummary("Was verlangt die Motion?", []summarySection{{text: text, source: "Eingereichter Text"}}, "Ganzer Text auf parlament.ch", 900, fonts)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sl.texts[0], " "); got != text {
		t.Errorf("text not whole: %q", got)
	}
	if size := sl.body.Metrics().Height.Ceil(); size < lineHeight(mustFace(t, summaryBodyMax)) {
		t.Errorf("a short text was set smaller than %v", summaryBodyMax)
	}
}

// A text too long for the card fills it: cut only once the smallest size is
// reached, marked as cut, and with no room left for another line.
func TestFitSummary_LongTextFillsTheCard(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("Der Bundesrat hat die Botschaft zur Änderung des Gesetzes verabschiedet und schlägt weitere Massnahmen vor. ", 40)
	room := 900
	sl, err := fitSummary("Was ändert die Vorlage?", []summarySection{{text: text, source: "Medienmitteilung des Bundesrates vom 05.06.2026"}}, "Ganzer Text auf parlament.ch", room, fonts)
	if err != nil {
		t.Fatal(err)
	}
	if sl.body.Metrics().Height.Ceil() != lineHeight(mustFace(t, summaryBodyMin)) {
		t.Errorf("a long text was cut before the smallest size")
	}
	got := strings.Join(sl.texts[0], " ")
	if !strings.HasSuffix(got, strings.TrimSpace(summaryCut)) {
		t.Errorf("a cut text is not marked: %q", got[len(got)-40:])
	}
	if h := sl.height(fonts); h > room {
		t.Errorf("the card overruns its room: %d > %d", h, room)
	} else if h+sl.textHeight(1) <= room-sl.textHeight(1) {
		t.Errorf("the cut left two or more lines empty: %d of %d", h, room)
	}
}

// A drafted initiative's demand gives way first: the draft keeps the room.
func TestFitSummary_TwoSectionsKeepTheDraft(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("Ein langer Satz über das, was die Initiative ursprünglich verlangt hat. ", 30)
	draft := "Die Kommission hat den Entwurf gutgeheissen. Der Bundesrat muss neu begründen, warum Notrecht zulässig ist."
	sl, err := fitSummary("Was ändert die Vorlage?", []summarySection{
		{label: "Die Initiative verlangte", text: long, source: "Eingereichter Text"},
		{label: "So wird sie umgesetzt", text: draft, source: "Medienmitteilung der Kommission vom 16.01.2026"},
	}, "Ganzer Text auf parlament.ch", 900, fonts)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sl.texts[1], " "); got != draft {
		t.Errorf("the draft was cut: %q", got)
	}
	if len(sl.sources[0]) == 0 || len(sl.sources[1]) == 0 {
		t.Errorf("each text needs its own source line")
	}
}

// A cut that would leave a sentence end within the last line stops there.
func TestCutToLines_EndsOnASentenceNearby(t *testing.T) {
	face := mustFace(t, summaryBodyMin)
	text := "Der erste Satz ist kurz und endet hier. Danach kommt ein zweiter Satz, der viel zu lang ist, um noch ganz auf die Karte zu passen, und weiter geht."
	width := 600
	lines := cutToLines(face, text, width, 2)
	got := strings.Join(lines, " ")
	if !strings.HasSuffix(got, "hier."+summaryCut) && !strings.Contains(got, "Danach") {
		t.Errorf("unexpected cut: %q", got)
	}
	if len(lines) > 2 {
		t.Errorf("cut to %d lines, want at most 2", len(lines))
	}
	// Abbreviations are no sentence ends.
	for _, w := range []string{"Abs.", "Art.", "z.B.", "2026."} {
		if endsSentence(w) {
			t.Errorf("%q read as a sentence end", w)
		}
	}
	if !endsSentence("zulässig.") || !endsSentence("Grundversorgung?") {
		t.Errorf("sentence ends not recognised")
	}
}

// A URL wider than the column wraps into more lines than the text has words;
// cutting it must neither overrun the word list nor index an empty prefix.
func TestCutToLines_OverlongWord(t *testing.T) {
	face := mustFace(t, summaryBodyMin)
	url := "https://www.parlament.ch/de/ratsbetrieb/suche-curia-vista/geschaeft?AffairId=" + strings.Repeat("20254040", 12)
	for _, text := range []string{url, url + " und weiter", "Siehe " + url + " und weiter im Text."} {
		for n := 1; n <= 3; n++ {
			if lines := cutToLines(face, text, 400, n); len(lines) == 0 || len(lines) > n {
				t.Errorf("cutToLines(%q…, %d) = %d lines", text[:12], n, len(lines))
			}
		}
	}
}

// Each section's text and source survive into the alt text, however long the
// first one is.
func TestSummaryAlt_KeepsEverySource(t *testing.T) {
	group := withSummary(testfixtures.SingleVoteAngenommen(), votes.Summary{
		Kind:   votes.SummaryImplemented,
		Asked:  strings.Repeat("Sehr lange Forderung. ", 100),
		Change: "Die Kommission hat den Entwurf gutgeheissen.",
		Source: "Medienmitteilung der Kommission vom 16.01.2026",
	})
	alt := summaryAlt(group)
	if n := len([]rune(alt)); n > maxAltRunes {
		t.Errorf("alt text is %d runes", n)
	}
	for _, want := range []string{"Eingereichter Text", "Die Kommission hat den Entwurf gutgeheissen.", "Medienmitteilung der Kommission vom 16.01.2026"} {
		if !strings.Contains(alt, want) {
			t.Errorf("alt text lacks %q:\n%s", want, alt)
		}
	}
}

func mustFace(t *testing.T, size float64) font.Face {
	t.Helper()
	f, err := loadFace(goregular.TTF, size)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
