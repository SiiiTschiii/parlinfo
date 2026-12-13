package platforms

// NoCard marks a thread post that carries no carousel card.
const NoCard = -1

// ThreadCards maps a vote thread onto the group's carousel: for each post, the
// index of the card it carries, or NoCard.
//
// The root carries the first card — the combined card of a lone vote, or the
// overview of a multi-vote group — which shows what the root says: the title
// and the verdicts. In a multi-vote group each vote's result card, at the
// index resultCards gives (imagegen.ResultCardIndices), goes on the reply that
// opens that vote, given by voteStarts (reply indices, the root not counted).
// A lone vote passes no resultCards: its one result card is on the root
// already.
//
// summaryCard and statusCard are the carousel indices of the card saying what
// the business asks for (imagegen.SummaryCardIndex) and of its status card
// (imagegen.StatusCardIndex), each NoCard where the group has none. The
// summary goes on the first reply, so a reader learns what was voted on right
// under the verdict; the status card goes on the second. Either is left out
// where its reply is missing or already opens a vote: a result card is never
// displaced. Without a summary the status card keeps the first reply, which
// opens with the next-step line it illustrates. A status card for one vote's
// bill has no post of its own to go on and stays in the carousel.
func ThreadCards(posts int, voteStarts, resultCards []int, summaryCard, statusCard int) []int {
	out := make([]int, posts)
	for i := range out {
		out[i] = NoCard
	}
	if posts == 0 {
		return out
	}
	out[0] = 0
	for v, reply := range voteStarts {
		if post := 1 + reply; v < len(resultCards) && post < posts {
			out[post] = resultCards[v]
		}
	}
	reply := 1
	for _, card := range []int{summaryCard, statusCard} {
		if card == NoCard {
			continue
		}
		if reply < posts && out[reply] == NoCard {
			out[reply] = card
		}
		reply++
	}
	return out
}
