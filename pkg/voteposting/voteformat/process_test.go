package voteformat

import (
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

func TestNextStepLine(t *testing.T) {
	group := func(p *votes.Process) []votes.Vote {
		v := votes.Vote{Type: "Normal"}
		v.Affair.Process = p
		return []votes.Vote{v}
	}
	open := &votes.Process{
		Steps: []votes.ProcessStep{
			{Label: "Nationalrat", State: votes.StepCurrent},
			{Label: "Ständerat", State: votes.StepNext},
		},
		Next: " In Kommission des Ständerats ",
	}
	ended := &votes.Process{
		Steps:       []votes.ProcessStep{{Label: "Nationalrat", State: votes.StepEnded}},
		Next:        "Erledigt",
		StatusLabel: "Stand der Beratungen:",
	}

	tests := []struct {
		name  string
		group []votes.Vote
		want  string
	}{
		{"no process", group(nil), ""},
		{"open business", group(open), "➡️ Nächster Schritt: In Kommission des Ständerats"},
		{"ended business", group(ended), "🏁 Stand der Beratungen: Erledigt"},
		{"next step not known", group(&votes.Process{Steps: []votes.ProcessStep{{Label: "Nationalrat", State: votes.StepCurrent}}}), ""},
		{"a line in place of the next step", group(&votes.Process{
			Steps:       []votes.ProcessStep{{Label: "Nationalrat", State: votes.StepCurrent}},
			StatusLabel: "Noch nicht endgültig:",
			Next:        "Schlussabstimmung beider Räte steht aus",
		}), "⏳ Noch nicht endgültig: Schlussabstimmung beider Räte steht aus"},
		{"invalid process", group(&votes.Process{Next: "In Kommission des Ständerats"}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NextStepLine(tt.group); got != tt.want {
				t.Errorf("NextStepLine = %q, want %q", got, tt.want)
			}
		})
	}
}

// A group whose bills each have their own process says a next step only where
// every bill's is the same: one bill without a process, or with another next
// step, and the line is left out rather than said for all of them.
func TestNextStepLine_PerBill(t *testing.T) {
	proc := func(next string) *votes.Process {
		return &votes.Process{
			Steps: []votes.ProcessStep{
				{Label: "Nationalrat", Detail: "Annahme in der Gesamtabstimmung", State: votes.StepCurrent, Verdict: votes.VerdictAdopted},
				{Label: next, State: votes.StepNext},
			},
			Next: next,
		}
	}
	group := func(ps ...*votes.Process) []votes.Vote {
		g := make([]votes.Vote, len(ps))
		for i, p := range ps {
			g[i].Language = votes.German
			g[i].Affair.Process = p
		}
		return g
	}
	// Equal Next, different steps: no process the group shares.
	other := proc("Mehrere Entwürfe in Beratung")
	other.Steps[0].Detail = "Ablehnung in der Gesamtabstimmung"

	for name, tt := range map[string]struct {
		group []votes.Vote
		want  string
	}{
		"same next step":    {group(proc("Mehrere Entwürfe in Beratung"), other), "➡️ Nächster Schritt: Mehrere Entwürfe in Beratung"},
		"another next step": {group(proc("Mehrere Entwürfe in Beratung"), proc("Erledigt")), ""},
		"a bill without":    {group(proc("Mehrere Entwürfe in Beratung"), nil), ""},
	} {
		t.Run(name, func(t *testing.T) {
			if votes.GroupProcess(tt.group) != nil {
				t.Fatal("the test's votes share a process")
			}
			if got := NextStepLine(tt.group); got != tt.want {
				t.Errorf("NextStepLine = %q, want %q", got, tt.want)
			}
		})
	}
}
