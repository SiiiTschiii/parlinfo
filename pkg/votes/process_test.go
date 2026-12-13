package votes

import (
	"fmt"
	"strings"
	"testing"
)

func open() Process {
	return Process{
		Steps: []ProcessStep{
			{Label: "Eingereicht", State: StepDone},
			{Label: "Nationalrat", Detail: "Angenommen", State: StepCurrent},
			{Label: "Ständerat", State: StepNext},
		},
		Next: "Der Ständerat entscheidet.",
	}
}

func ended() Process {
	return Process{
		Steps: []ProcessStep{
			{Label: "Eingereicht", State: StepDone},
			{Label: "Nationalrat", Detail: "Ablehnung", State: StepEnded},
		},
		Next:        "Erledigt",
		StatusLabel: "Stand der Beratungen:",
	}
}

func completed() Process {
	return Process{
		Steps: []ProcessStep{
			{Label: "Schlussabstimmung Ständerat", State: StepDone},
			{Label: "Schlussabstimmung Nationalrat", Detail: "angenommen", State: StepCompleted},
		},
		Next:        "Vom Parlament angenommen.",
		StatusLabel: "Stand der Beratungen:",
	}
}

func TestProcessValidate(t *testing.T) {
	tests := []struct {
		name  string
		p     func() Process
		valid bool
	}{
		{"open business", open, true},
		{"ended business", ended, true},
		{"ended business without the source's status heading", func() Process {
			p := ended()
			p.StatusLabel = ""
			return p
		}, false},
		{"no steps", func() Process { return Process{Next: "x"} }, false},
		{"too many steps", func() Process {
			p := open()
			for len(p.Steps) <= MaxProcessSteps {
				p.Steps = append([]ProcessStep{{Label: "Kommission", State: StepDone}}, p.Steps...)
			}
			return p
		}, false},
		// The path to come, as far as it is certain: the Ständerat's
		// committee, its plenary, both chambers' final votes.
		{"several steps to come", func() Process {
			p := open()
			p.Steps = append(p.Steps, ProcessStep{Label: "Schlussabstimmungen beider Räte", State: StepNext})
			return p
		}, true},
		{"a completed business with the Referendumsfrist to come", func() Process {
			p := completed()
			p.Steps = append(p.Steps, ProcessStep{Label: "Referendumsfrist", Detail: "100 Tage", State: StepNext})
			return p
		}, true},
		{"a next step's text without the step, as a next step", func() Process {
			p := open()
			p.Steps = p.Steps[:2]
			return p
		}, false},
		{"open business whose next step is not known", func() Process {
			p := open()
			p.Steps, p.Next = p.Steps[:2], ""
			return p
		}, true},
		{"open business with a line in place of the next step", func() Process {
			p := open()
			p.Steps = p.Steps[:2]
			p.StatusLabel, p.Next = "Noch nicht endgültig:", "Schlussabstimmung beider Räte steht aus"
			return p
		}, true},
		{"no step for this vote", func() Process {
			p := open()
			p.Steps[1].State = StepDone
			return p
		}, false},
		{"two steps for this vote", func() Process {
			p := open()
			p.Steps[2].State = StepCurrent
			return p
		}, false},
		{"a step to come before this vote's", func() Process {
			p := open()
			p.Steps[0].State = StepNext
			return p
		}, false},
		{"a step taken after this vote's", func() Process {
			p := open()
			p.Steps[2].State = StepDone
			return p
		}, false},
		{"a step without a label", func() Process {
			p := open()
			p.Steps[0].Label = " "
			return p
		}, false},
		{"next step at the limit", func() Process {
			p := open()
			p.Next = strings.Repeat("x", MaxNextRunes)
			return p
		}, true},
		{"next step over the limit", func() Process {
			p := open()
			p.Next = strings.Repeat("x", MaxNextRunes+1)
			return p
		}, false},
		{"open business without a next step", func() Process {
			p := open()
			p.Next = ""
			return p
		}, false},
		{"ended business without the word for closed", func() Process {
			p := ended()
			p.Next = ""
			return p
		}, false},
		{"steps after the one that ended the business", func() Process {
			p := ended()
			p.Steps = append(p.Steps, ProcessStep{Label: "Ständerat", State: StepNext})
			return p
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.p()
			if err := p.Validate(); (err == nil) != tt.valid {
				t.Errorf("Validate() = %v, want valid=%v", err, tt.valid)
			}
		})
	}
}

func TestProcessOpen(t *testing.T) {
	unknown := open()
	unknown.Steps, unknown.Next = unknown.Steps[:2], ""
	for _, c := range []struct {
		name string
		p    Process
		want bool
	}{{"next step known", open(), false}, {"ended", ended(), false}, {"next step not known", unknown, true}} {
		if got := c.p.Open(); got != c.want {
			t.Errorf("%s: Open() = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProcessEnded(t *testing.T) {
	if open().Ended() {
		t.Error("an open business reports itself ended")
	}
	if !ended().Ended() {
		t.Error("an ended business reports itself open")
	}
}

// GroupProcess reports a process only where every vote of the group agrees on
// it: anything less is a guess at which vote is right.
func TestGroupProcess(t *testing.T) {
	withP := func(p *Process) Vote {
		v := Vote{Type: "Normal"}
		v.Affair.Process = p
		return v
	}
	o, o2, e := open(), open(), ended()
	invalid := open()
	invalid.Next = ""

	tests := []struct {
		name  string
		group []Vote
		want  *Process
	}{
		{"empty group", nil, nil},
		{"no process", []Vote{withP(nil)}, nil},
		{"lone vote", []Vote{withP(&o)}, &o},
		{"every vote agrees", []Vote{withP(&o), withP(&o2)}, &o},
		{"one vote without", []Vote{withP(&o), withP(nil)}, nil},
		{"votes disagree", []Vote{withP(&o), withP(&e)}, nil},
		{"invalid process", []Vote{withP(&invalid)}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GroupProcess(tt.group); !got.Equal(tt.want) {
				t.Errorf("GroupProcess = %+v, want %+v", got, tt.want)
			}
		})
	}

	t.Run("election business", func(t *testing.T) {
		v := withP(&o)
		v.Type = AttendanceType
		v.Affair.Type = WahlAffairType
		if got := GroupProcess([]Vote{v}); got != nil {
			t.Errorf("an election roll call reported a process: %+v", got)
		}
	})
}

func TestTrimHistory(t *testing.T) {
	steps := func(labels ...string) []ProcessStep {
		var s []ProcessStep
		for _, l := range labels {
			s = append(s, ProcessStep{Label: l, State: StepDone})
		}
		return s
	}
	labels := func(s []ProcessStep) string {
		var out []string
		for _, x := range s {
			if x.State == StepSkipped {
				out = append(out, fmt.Sprintf("(%d)", x.Skipped))
				continue
			}
			out = append(out, x.Label)
		}
		return strings.Join(out, ",")
	}
	all := steps("a", "b", "c", "d", "e", "f")
	for room, want := range map[int]string{0: "", 1: "f", 2: "e,f", 3: "a,(4),f", 4: "a,(3),e,f", 6: "a,b,c,d,e,f", 9: "a,b,c,d,e,f"} {
		if got := labels(TrimHistory(all, room)); got != want {
			t.Errorf("TrimHistory(6 steps, %d) = %q, want %q", room, got, want)
		}
	}
}

// A trimmed history is a valid one: the placeholder needs no label, but it
// may stand only among the steps taken.
func TestValidate_SkippedSteps(t *testing.T) {
	p := open()
	p.Steps = append(TrimHistory(steps6(), 4), p.Steps[1:]...)
	if err := p.Validate(); err != nil {
		t.Errorf("trimmed history is invalid: %v", err)
	}
	p.Steps = append(p.Steps, ProcessStep{State: StepSkipped, Skipped: 2})
	if p.Validate() == nil {
		t.Error("a skip after this vote's step passed")
	}
}

func steps6() []ProcessStep {
	var s []ProcessStep
	for _, l := range []string{"a", "b", "c", "d", "e", "f"} {
		s = append(s, ProcessStep{Label: l, State: StepDone})
	}
	return s
}
