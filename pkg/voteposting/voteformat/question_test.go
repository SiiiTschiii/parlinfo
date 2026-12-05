package voteformat

import (
	"strings"
	"testing"
)

// The Ja line never pushes a fitting entry past its limit: the label gives
// way for it and keeps its number. A label already too long on its own is
// left as it was.
func TestFitNumberedSubVoteLabel_LineBelow(t *testing.T) {
	measure := func(s string) int { return len([]rune(s)) }
	truncate := func(s string, n int) string { return string([]rune(s)[:n]) + "…" }
	v := numberedVote("33424", 0)
	v.Subtitle = "Gesamtabstimmung: Voranschlag 2027"
	label := SubVoteLabel(v, 0, 2)
	full := NumberedSubVoteLabel(v, 0, 2)
	const line = "Ja: Annahme der Vorlage (die Kommissionsmehrheit beantragte Ablehnung)\n"

	if got := FitNumberedSubVoteLabel(v, 0, 2, line, measure(full)+measure(line), measure, truncate); got != full {
		t.Errorf("room for all: %q, want %q", got, full)
	}
	room := measure(full) + measure(line) - 5
	got := FitNumberedSubVoteLabel(v, 0, 2, line, room, measure, truncate)
	if measure(got)+measure(line) > room || !strings.HasSuffix(got, "… (Nr. 33424)") {
		t.Errorf("room short by 5: %q, want the label cut to fit with the number kept", got)
	}
	if got := FitNumberedSubVoteLabel(v, 0, 2, line, measure(label)-1, measure, truncate); got != full {
		t.Errorf("label too long on its own: %q, want it left whole", got)
	}
}
