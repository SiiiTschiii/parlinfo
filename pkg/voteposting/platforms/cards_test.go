package platforms

import (
	"reflect"
	"testing"
)

func TestThreadCards(t *testing.T) {
	tests := []struct {
		name       string
		results    []int
		posts      int
		voteStarts []int
		summary    int
		status     int
		want       []int
	}{
		{"lone vote: card on the root only", nil, 2, []int{0}, NoCard, NoCard, []int{0, NoCard}},
		{"each vote's card on the reply opening it", []int{1, 2, 3}, 4, []int{0, 1, 2}, NoCard, NoCard, []int{0, 1, 2, 3}},
		{"a vote spilling over leaves its continuation bare", []int{1, 2}, 5, []int{0, 2}, NoCard, NoCard, []int{0, 1, NoCard, 2, NoCard}},
		{"election notice: one post, one card", nil, 1, nil, NoCard, NoCard, []int{0}},
		{"no posts", []int{1, 2}, 0, nil, NoCard, NoCard, []int{}},

		{"lone vote: status card on the first reply", nil, 3, []int{0}, NoCard, 1, []int{0, 1, NoCard}},
		{"lone vote with no reply: status card left out", nil, 1, []int{0}, NoCard, 1, []int{0}},
		// The links take the first reply, so the votes start one further down
		// and their cards one index later, after the status card.
		{"multi-vote: status card on the links reply, results after it", []int{2, 3}, 4, []int{1, 2}, NoCard, 1, []int{0, 1, 2, 3}},
		// No links: the first reply opens vote 1, whose card it keeps.
		{"multi-vote: a result card is never displaced", []int{2, 3}, 3, []int{0, 1}, NoCard, 1, []int{0, 2, 3}},
		// Each bill's status card follows its result card, so the second
		// vote's result is at 3, not 2; the status cards stay off the thread.
		{"bills apart: results skip each vote's status card", []int{1, 3}, 3, []int{0, 1}, NoCard, NoCard, []int{0, 1, 3}},
		// The summary takes the first reply, the status card the second.
		{"lone vote with a summary: summary first, status second", nil, 3, []int{0}, 1, 2, []int{0, 1, 2}},
		{"lone vote with a summary and no status", nil, 3, []int{0}, 1, NoCard, []int{0, 1, NoCard}},
		{"lone vote with a summary, one reply: status left out", nil, 2, []int{0}, 1, 2, []int{0, 1}},
		// The second reply opens vote 1 and keeps its result card.
		{"multi-vote with a summary: no result displaced", []int{3, 4}, 4, []int{1, 2}, 1, 2, []int{0, 1, 3, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ThreadCards(tt.posts, tt.voteStarts, tt.results, tt.summary, tt.status); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ThreadCards = %v, want %v", got, tt.want)
			}
		})
	}
}
