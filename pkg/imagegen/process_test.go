package imagegen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/voteposting/testfixtures"
	"github.com/siiitschiii/parlinfo/pkg/voteposting/voteformat"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// crowdedProcess is the most a status card has to hold: votes.MaxProcessSteps
// steps, each detail long enough to wrap, and a next step of the longest length
// a process may carry, which is more than the footer's two lines hold.
func crowdedProcess() votes.Process {
	detail := "Die vorberatende Kommission prüft das Geschäft und stellt dem Rat einen Antrag"
	next := []rune(strings.Repeat("Die Kommission des Ständerats entscheidet, ob sie zustimmt. ", 3))
	p := votes.Process{Next: strings.TrimSpace(string(next[:votes.MaxNextRunes]))}
	for i := 0; i < votes.MaxProcessSteps; i++ {
		state := votes.StepDone
		switch i {
		case votes.MaxProcessSteps - 2:
			state = votes.StepCurrent
		case votes.MaxProcessSteps - 1:
			state = votes.StepNext
		}
		p.Steps = append(p.Steps, votes.ProcessStep{Label: "Kommission des Ständerats", Detail: detail, State: state})
	}
	return p
}

// A crowded status card under the longest title any fixture has still fits its
// frame: the steps keep every row, the title gives way, and the content clears
// both the band and the footer.
func TestStatusCard_FitsTheCrowdedCase(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	group := testfixtures.ExtremeTitleFullRoster()
	p := crowdedProcess()
	if err := p.Validate(); err != nil {
		t.Fatalf("the test's own process is invalid: %v", err)
	}
	group[0].Affair.Process = &p

	bg := SelectColor(group[0].Jurisdiction, group[0].Affair.Number)
	cards := carouselCards(group, bg, fonts)
	if len(cards) != 2 || cards[1].name != "status card" {
		t.Fatalf("want the combined card then the status card, got %d cards", len(cards))
	}
	if n := len(cards[0].footer.lines(fonts)); n != footerMaxLines {
		t.Errorf("footer wraps to %d lines, want it cut at %d", n, footerMaxLines)
	}
	// The description is cut for length here; the next step, which the
	// footer shows, has to survive the cut.
	if !strings.Contains(cards[1].alt, p.Next) {
		t.Errorf("status card alt text lost the next step:\n%s", cards[1].alt)
	}

	for _, c := range cards {
		inset := c.inset(fonts)
		dry := newCursor(inset, imgHeight)
		mustLayout(t, c, nil, dry, inset)
		startY := centredStart(inset, dry.contentHeight())
		if bottom := startY + dry.contentHeight(); bottom > imgHeight-padding {
			t.Errorf("%s: content ends %dpx into the footer", c.name, bottom-(imgHeight-padding))
		}
		if gap := startY - inset; gap < padding {
			t.Errorf("%s: content starts %dpx below the band, under the %dpx margin", c.name, gap, padding)
		}
	}

	steps := statusSteps(&p, votes.German, fonts, 1)
	if got := stepsHeight(steps, fonts); got <= 0 {
		t.Fatalf("steps measure %dpx", got)
	}
	if titleBudget(cards[1].inset(fonts), statusReserve(group[0], &p, nil, statusSteps(&p, votes.German, fonts, 2), fonts)) >= statusMinTitle {
		t.Error("the crowded case no longer needs the one-line fallback; make it more crowded so the fallback stays tested")
	}
}

// The footer is charged to the card's content, not drawn over it: a card with
// one is laid out shorter by exactly its height.
func TestFooter_IsReservedNotOverlaid(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	group := testfixtures.ProcessGemeinderatPostulat()
	bg := SelectColor(group[0].Jurisdiction, group[0].Affair.Number)
	with := carouselCards(group, bg, fonts)[0]
	without := with
	without.footer = cardFooter{}

	foot := with.footer.height(fonts)
	if foot <= footerGap(fonts) {
		t.Fatalf("footer reserves %dpx, no more than its gap", foot)
	}
	if got := with.inset(fonts) - without.inset(fonts); got != foot {
		t.Errorf("footer adds %dpx to the inset, want its height %d", got, foot)
	}
}

// Every card of a group with a process carries the next step where a reader
// meets it: the first card's footer, and the alt text of both that card and
// the status card.
func TestProcessCards_SayWhatComesNext(t *testing.T) {
	for name, group := range map[string][]votes.Vote{
		"open":  testfixtures.ProcessNationalratMotion(),
		"ended": testfixtures.ProcessGemeinderatAbgelehnt(),
		"multi": testfixtures.ProcessMultiVote(),
	} {
		t.Run(name, func(t *testing.T) {
			fonts, err := loadFontSet()
			if err != nil {
				t.Fatal(err)
			}
			bg := SelectColor(group[0].Jurisdiction, group[0].Affair.Number)
			cards := carouselCards(group, bg, fonts)
			if !HasStatusCard(group) || cards[1].name != "status card" {
				t.Fatalf("status card is not second: %q", cards[1].name)
			}
			want := votes.GroupProcess(group).Next
			for _, c := range cards[:2] {
				if c.footer.text == "" || !strings.Contains(c.footer.text, want) {
					t.Errorf("%s: footer %q does not say %q", c.name, c.footer.text, want)
				}
				if !strings.Contains(c.alt, want) {
					t.Errorf("%s: alt text does not say %q:\n%s", c.name, want, c.alt)
				}
			}
			for i := 0; len(group) > 1 && i < len(group); i++ {
				c := cards[ResultCardIndex(group, i)]
				if c.footer.text != "" {
					t.Errorf("%s carries the footer; only the first card and the status card do", c.name)
				}
			}
		})
	}
}

// A group whose votes' bills stand apart has no process it shares: no footer
// on the overview and no status card second, but a status card after each
// result card whose vote has a process, saying that bill's next step. The
// indices the platforms map their posts by follow the cards.
func TestProcessCards_PerBill(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	// Three votes: the first and last on bills with processes of their own,
	// the middle one on a bill with none.
	group := testfixtures.ProcessMultiVote()
	group = append(group, group[len(group)-1])
	own := *votes.GroupProcess(group[:1])
	own.Bill = "Entwurf 3 von 4"
	other := own
	other.Next = "Erledigt"
	for i := range group {
		group[i].Affair.Process = nil
	}
	group[0].Affair.Process = &own
	group[2].Affair.Process = &other

	bg := SelectColor(group[0].Jurisdiction, group[0].Affair.Number)
	cards := carouselCards(group, bg, fonts)
	var names []string
	for _, c := range cards {
		names = append(names, c.name)
	}
	want := []string{"title card", "result card 1", "status card 1", "result card 2", "result card 3", "status card 3"}
	if strings.Join(names, ", ") != strings.Join(want, ", ") {
		t.Fatalf("cards = %v, want %v", names, want)
	}
	if cards[0].footer.text != "" {
		t.Errorf("overview carries the footer %q for votes that do not share it", cards[0].footer.text)
	}
	for i, next := range map[int]string{2: own.Next, 5: other.Next} {
		if cards[i].footer.text != next || !strings.Contains(cards[i].alt, next) {
			t.Errorf("%s: footer %q, want %q in it and its alt text", cards[i].name, cards[i].footer.text, next)
		}
	}
	// Each bill's status card pairs with its result card: the same badge and
	// title, and none of the business's own numbering of its bills.
	for _, i := range []int{0, 2} {
		status := cards[ResultCardIndex(group, i)+1]
		if want := formatProgressBadge(group[i].Language, i+1, len(group)); status.corner.badge != want {
			t.Errorf("%s: badge %q, want %q", status.name, status.corner.badge, want)
		}
		if label := voteformat.CardSubVoteLabel(group[i], i, len(group)); label == "" || !strings.Contains(status.alt, label) {
			t.Errorf("%s: alt text does not carry the result card's title %q:\n%s", status.name, label, status.alt)
		}
		if strings.Contains(status.alt, "Entwurf 3 von 4") {
			t.Errorf("%s: alt text names the bill by the business's numbering:\n%s", status.name, status.alt)
		}
	}
	for i := range group {
		if got, want := cards[ResultCardIndex(group, i)].name, fmt.Sprintf("result card %d", i+1); got != want {
			t.Errorf("ResultCardIndex(%d) points at %q, want %q", i, got, want)
		}
	}
}

// Steps left out of a long history show on the card and in its description,
// so neither reads as though the steps on either side followed one another.
func TestStatusCard_ShowsSkippedSteps(t *testing.T) {
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	group := testfixtures.ProcessNationalratMotion()
	p := *votes.GroupProcess(group)
	p.Steps = append([]votes.ProcessStep{p.Steps[0], {State: votes.StepSkipped, Skipped: 3}}, p.Steps[1:]...)
	if err := p.Validate(); err != nil {
		t.Fatalf("invalid: %v", err)
	}
	for i := range group {
		group[i].Affair.Process = &p
	}
	bg := SelectColor(group[0].Jurisdiction, group[0].Affair.Number)
	status := carouselCards(group, bg, fonts)[1]
	if !strings.Contains(status.alt, "… 3 weitere Schritte") {
		t.Errorf("alt text does not say steps were left out:\n%s", status.alt)
	}
	if got := statusSteps(&p, votes.German, fonts, 2)[1].label; got != "3 weitere Schritte" {
		t.Errorf("skip label = %q", got)
	}
	if _, err := renderCard(status, bg, fonts); err != nil {
		t.Fatal(err)
	}
}

// A process whose business goes on without a known next step runs its line on
// past this vote, whether or not it says more; one with a next step draws that
// step instead, and a closed one stops at the vote.
func TestPendingTail(t *testing.T) {
	this := votes.ProcessStep{Label: "Nationalrat", Detail: "Annahme in der Gesamtabstimmung", State: votes.StepCurrent, Verdict: votes.VerdictAdopted}
	pending := &votes.Process{Steps: []votes.ProcessStep{this}, StatusLabel: "Noch nicht endgültig:", Next: "Schlussabstimmung beider Räte steht aus"}
	unknown := &votes.Process{Steps: []votes.ProcessStep{this}}
	known := &votes.Process{Steps: []votes.ProcessStep{this, {Label: "In Kommission des Ständerats", State: votes.StepNext}}, Next: "In Kommission des Ständerats"}
	closed := &votes.Process{Steps: []votes.ProcessStep{{Label: "Nationalrat", State: votes.StepEnded}}, StatusLabel: "Stand der Beratungen:", Next: "Erledigt"}
	for _, c := range []struct {
		name string
		p    *votes.Process
		want bool
	}{{"not done, next step not known", pending, true}, {"next step not known", unknown, true}, {"next step known", known, false}, {"closed", closed, false}} {
		if got := pendingTail(c.p) > 0; got != c.want {
			t.Errorf("%s: tail = %v, want %v", c.name, got, c.want)
		}
	}

	// The crowded case still fits with the tail.
	fonts, err := loadFontSet()
	if err != nil {
		t.Fatal(err)
	}
	group := testfixtures.ExtremeTitleFullRoster()
	p := crowdedProcess()
	p.Steps = p.Steps[:len(p.Steps)-1]
	p.StatusLabel, p.Next = pending.StatusLabel, pending.Next
	if err := p.Validate(); err != nil {
		t.Fatalf("invalid: %v", err)
	}
	group[0].Affair.Process = &p
	bg := SelectColor(group[0].Jurisdiction, group[0].Affair.Number)
	for _, c := range carouselCards(group, bg, fonts) {
		if _, err := renderCard(c, bg, fonts); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A step carries a tick or a cross only for what it decided, and the plain disc
// where it decided nothing. This vote's step follows the same rule:
// the business goes on after a rejected Gesamtabstimmung too, so its state
// alone would tick the 26.041 card whose drafts went both ways.
func TestStepMarkKind(t *testing.T) {
	for _, c := range []struct {
		name    string
		state   votes.StepState
		verdict votes.StepVerdict
		want    markKind
	}{
		{"filed, in committee", votes.StepDone, votes.VerdictNone, markNone},
		{"adopted before", votes.StepDone, votes.VerdictAdopted, markAccepted},
		{"refused before, business went on", votes.StepDone, votes.VerdictRejected, markRejected},
		{"adopted, business goes on", votes.StepCurrent, votes.VerdictAdopted, markAccepted},
		{"rejected, business goes on", votes.StepCurrent, votes.VerdictRejected, markRejected},
		{"bills went both ways", votes.StepCurrent, votes.VerdictNone, markNone},
		{"Schlussabstimmung adopted", votes.StepCompleted, votes.VerdictNone, markAccepted},
		{"business ended", votes.StepEnded, votes.VerdictNone, markRejected},
	} {
		if got := stepMarkKind(c.state, c.verdict); got != c.want {
			t.Errorf("%s: mark = %d, want %d", c.name, got, c.want)
		}
	}
}
