package voteformat

import (
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

func numberedVote(number string, count int) votes.Vote {
	return votes.Vote{
		Body:     "Nationalrat",
		Number:   number,
		Date:     time.Date(2026, 12, 3, 17, 14, 0, 0, time.UTC),
		Subtitle: "Gesamtabstimmung",
		Affair:   votes.Affair{Number: "26.041", Type: "Geschäft des Bundesrates", VoteCount: count},
	}
}

func TestSelectionLine(t *testing.T) {
	group := func(n, count int) []votes.Vote {
		g := make([]votes.Vote, n)
		for i := range g {
			g[i] = numberedVote("33424", count)
		}
		return g
	}
	tests := []struct {
		name  string
		group []votes.Vote
		want  string
	}{
		{"several left out", group(4, 105), "Gepostet werden nur Gesamt- und Schlussabstimmungen. Die übrigen 101 Abstimmungen zu diesem Geschäft sind nicht abgebildet."},
		{"one left out", group(3, 4), "Gepostet werden nur Gesamt- und Schlussabstimmungen. Die übrige Abstimmung zu diesem Geschäft ist nicht abgebildet."},
		{"none left out", group(3, 3), ""},
		{"not counted", group(3, 0), ""},
	}
	for _, tt := range tests {
		if got := SelectionLine(tt.group); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The business number is printed only beside a vote number: alone it points
// at every vote on the business, and the Zürich bodies, which have no vote
// number, already carry it in their titles.
func TestNumbersArePrintedAsAPair(t *testing.T) {
	numbered := []votes.Vote{numberedVote("33424", 0)}
	if got, want := GroupPrefixLine(numbered), "Geschäft des Bundesrates 26.041 · Gesamtabstimmung"; got != want {
		t.Errorf("prefix = %q, want %q", got, want)
	}
	if got, want := PostHeadline(numbered), "Nationalrat | Abstimmung Nr. 33424 vom 03.12.2026 (17:14)"; got != want {
		t.Errorf("headline = %q, want %q", got, want)
	}

	bare := []votes.Vote{numberedVote("", 0)}
	if got := GroupPrefixLine(bare); strings.Contains(got, "26.041") {
		t.Errorf("prefix without a vote number = %q, names the business number", got)
	}
	if got := PostHeadline(bare); strings.Contains(got, "Nr.") {
		t.Errorf("headline without a vote number = %q, names one", got)
	}
}

// The card's label line leaves the business number to the corner.
func TestCardPrefixLeavesTheNumberToTheCorner(t *testing.T) {
	group := []votes.Vote{numberedVote("33424", 0), numberedVote("33425", 0)}
	if got, want := GroupPrefixLineCapped(group, 0), "Geschäft des Bundesrates"; got != want {
		t.Errorf("card prefix = %q, want %q", got, want)
	}
	if got, want := NumberedSubVoteLabel(group[1], 1, 2), "Gesamtabstimmung (Nr. 33425)"; got != want {
		t.Errorf("label = %q, want %q", got, want)
	}
}

func TestVoteNumberIsWordedPerLanguage(t *testing.T) {
	v := numberedVote("33424", 0)
	for l, want := range map[votes.Language]string{votes.German: "Nr. 33424", votes.French: "n° 33424", votes.Italian: "n. 33424"} {
		v.Language = l
		if got := VoteNumber(v); got != want {
			t.Errorf("%s: %q, want %q", l, got, want)
		}
	}
}

// A lone vote whose date could not be read still carries its number.
func TestHeadlineWithoutDateKeepsTheNumber(t *testing.T) {
	v := numberedVote("33424", 0)
	v.Date = time.Time{}
	if got, want := PostHeadline([]votes.Vote{v}), "Nationalrat | Abstimmung Nr. 33424"; got != want {
		t.Errorf("headline = %q, want %q", got, want)
	}
}

// The number never pushes a fitting entry past its limit: the label gives way
// for it. A label already too long is left as it was.
func TestFitNumberedSubVoteLabel(t *testing.T) {
	measure := func(s string) int { return len([]rune(s)) }
	truncate := func(s string, n int) string { return string([]rune(s)[:n]) + "…" }
	v := numberedVote("33424", 0)
	v.Subtitle = "Vote final: Arrêté fédéral relatif à l’initiative populaire"
	v.Language = votes.French
	label := SubVoteLabel(v, 0, 2)
	full := NumberedSubVoteLabel(v, 0, 2)

	if got := FitNumberedSubVoteLabel(v, 0, 2, "", measure(full), measure, truncate); got != full {
		t.Errorf("room for all: %q, want %q", got, full)
	}
	got := FitNumberedSubVoteLabel(v, 0, 2, "", measure(label), measure, truncate)
	if measure(got) > measure(label) || !strings.HasSuffix(got, "… (n° 33424)") {
		t.Errorf("room for the label alone: %q, want it cut to %d with the number kept", got, measure(label))
	}
	if got := FitNumberedSubVoteLabel(v, 0, 2, "", measure(label)-1, measure, truncate); got != full {
		t.Errorf("label already too long: %q, want it left whole", got)
	}
}
