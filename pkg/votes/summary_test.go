package votes

import "testing"

func TestSummaryValidate(t *testing.T) {
	valid := []Summary{
		{Kind: SummaryMotion, Asked: "Der Bundesrat wird beauftragt."},
		{Kind: SummaryBill, Change: "Das Gesetz wird geändert.", Source: "Medienmitteilung des Bundesrates vom 05.06.2026"},
		{Kind: SummaryImplemented, Asked: "a", Change: "b", Source: "Medienmitteilung der Kommission"},
	}
	for _, s := range valid {
		if err := s.Validate(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	invalid := []Summary{
		{Kind: SummaryMotion},
		{Kind: SummaryBill, Change: "Das Gesetz wird geändert."}, // no source
		{Kind: SummaryImplemented, Asked: "a"},
		{Asked: "no kind"},
	}
	for _, s := range invalid {
		if err := s.Validate(); err == nil {
			t.Errorf("%+v validated", s)
		}
	}
}

// Votes of one group that disagree about their business show no summary.
func TestGroupSummary(t *testing.T) {
	a := &Summary{Kind: SummaryMotion, Asked: "A."}
	b := &Summary{Kind: SummaryMotion, Asked: "B."}
	same := []Vote{{Affair: Affair{Summary: a}}, {Affair: Affair{Summary: &Summary{Kind: SummaryMotion, Asked: "A."}}}}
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
