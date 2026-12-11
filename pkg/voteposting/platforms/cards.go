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
// statusCard is the carousel index of the status card for the whole group
// (imagegen.StatusCardIndex), or NoCard where it has none: 1, or 2 behind the
// card saying what the business asks for. It goes on the first reply, which
// opens with the links and the next-step line the card illustrates, provided
// that reply carries no vote's card already — it never does while the group
// has links, which every source supplies. Where it would, the status card is
// left out of the thread rather than displacing a result. A status card for
// one vote's bill has no post of its own to go on and stays in the carousel.
func ThreadCards(posts int, voteStarts, resultCards []int, statusCard int) []int {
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
	if statusCard != NoCard && posts > 1 && out[1] == NoCard {
		out[1] = statusCard
	}
	return out
}
