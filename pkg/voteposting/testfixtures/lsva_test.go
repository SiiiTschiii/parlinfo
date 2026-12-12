package testfixtures

import (
	"testing"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Each benchmark post's Fraktion rows account for its totals, chair excluded:
// a fixture the golden file pins must not contradict itself.
func TestLSVAFixturesAddUp(t *testing.T) {
	for name, f := range map[string]func() []votes.Vote{
		"lsva-1": LSVANationalratGesamt, "lsva-2": LSVAStaenderatGesamt,
		"lsva-3": LSVAStaenderatSchluss, "lsva-4": LSVANationalratSchluss,
	} {
		for _, v := range f() {
			if !votes.IsBreakdownComplete(v) {
				t.Errorf("%s: Fraktion rows do not add up to %d:%d:%d, %d absent", name, *v.Yes, *v.No, *v.Abstention, *v.Absent)
			}
			if err := v.Affair.Process.Validate(); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}
