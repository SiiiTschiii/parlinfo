package voteformat

import "testing"

// The Ja line never pushes a fitting entry past its limit: the label gives
// way for it. A label already too long on its own is left as it was.
func TestFitLabelAbove(t *testing.T) {
	measure := func(s string) int { return len([]rune(s)) }
	truncate := func(s string, n int) string { return string([]rune(s)[:n]) + "…" }
	const label = "Gesamtabstimmung: Voranschlag 2027"
	const line = "Ja: Annahme der Vorlage (die Kommissionsmehrheit beantragte Ablehnung)\n"

	if got := FitLabelAbove(label, line, measure(label)+measure(line), measure, truncate); got != label {
		t.Errorf("room for both: %q, want the label whole", got)
	}
	got := FitLabelAbove(label, line, measure(label)+measure(line)-5, measure, truncate)
	if measure(got)+measure(line) > measure(label)+measure(line)-5 || got[len(got)-len("…"):] != "…" {
		t.Errorf("room short by 5: %q, want the label cut to fit", got)
	}
	if got := FitLabelAbove(label, line, measure(label)-1, measure, truncate); got != label {
		t.Errorf("label too long on its own: %q, want it left whole", got)
	}
	if got := FitLabelAbove(label, "", 3, measure, truncate); got != label {
		t.Errorf("no line: %q, want the label whole", got)
	}
}
