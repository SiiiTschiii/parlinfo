package votes

import "testing"

func TestSummaryValidate(t *testing.T) {
	valid := []Summary{
		{Kind: SummaryMotion, Asked: "Der Bundesrat wird beauftragt.", Site: "parlament.ch"},
		{Kind: SummaryBill, Change: "Das Gesetz wird geändert.", Source: "Medienmitteilung des Bundesrates vom 05.06.2026", Site: "parlament.ch"},
	}
	for _, s := range valid {
		if err := s.Validate(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	invalid := []Summary{
		{Kind: SummaryMotion, Site: "parlament.ch"},
		{Kind: SummaryBill, Change: "Das Gesetz wird geändert.", Site: "parlament.ch"}, // no source
		{Asked: "no kind", Site: "parlament.ch"},
		{Kind: SummaryMotion, Asked: "Der Bundesrat wird beauftragt."}, // no site
	}
	for _, s := range invalid {
		if err := s.Validate(); err == nil {
			t.Errorf("%+v validated", s)
		}
	}
}

// Votes of one group that disagree about their business show no summary.
func TestGroupSummary(t *testing.T) {
	a := &Summary{Kind: SummaryMotion, Asked: "A.", Site: "parlament.ch"}
	b := &Summary{Kind: SummaryMotion, Asked: "B.", Site: "parlament.ch"}
	same := []Vote{{Affair: Affair{Summary: a}}, {Affair: Affair{Summary: &Summary{Kind: SummaryMotion, Asked: "A.", Site: "parlament.ch"}}}}
	if GroupSummary(same) == nil {
		t.Error("equal summaries: none reported")
	}
	if GroupSummary([]Vote{{Affair: Affair{Summary: a}}, {Affair: Affair{Summary: b}}}) != nil {
		t.Error("disagreeing summaries: one reported")
	}
	if GroupSummary([]Vote{{Affair: Affair{Summary: a}}, {}}) != nil {
		t.Error("one vote without: one reported")
	}
}
