package openparldata

import (
	"log"
	"strconv"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// listedAffair is an affair as one of its votings names it.
type listedAffair struct {
	id    int64
	title string
	// votingID is a voting the API does link to the affair, which is how the
	// affair is fetched.
	votingID int64
}

// affairKey is what a vote and its affair are matched on: the sitting day and
// the title.
func affairKey(day, title string) string {
	return day + "|" + normalizeHeadline(title)
}

// rememberAffair records which affair a listed voting belongs to, under both
// of its titles, for adoptAffairs.
func (c *Client) rememberAffair(v votingDTO) {
	if v.AffairID == nil {
		return
	}
	a := listedAffair{id: *v.AffairID, title: deref(v.AffairTitleDe), votingID: v.ID}
	day := parseDate(v.Date).Format(dateOnlyLayout)
	for _, title := range []string{deref(v.TitleDe), a.title} {
		if title == "" {
			continue
		}
		key := affairKey(day, title)
		if c.listedAffairs[key] == nil {
			c.listedAffairs[key] = make(map[int64]listedAffair)
		}
		c.listedAffairs[key][a.id] = a
	}
}

// adoptAffairs gives a vote served without an affair the one that other votes
// of the same day and title have.
//
// The link is lost upstream per agenda item. On 14.12.2026 the budget was on
// the agenda three times; two items arrived linked to it and the third, with 17
// votes, did not. Each of those votes was then a business of its own and got a
// post of its own, hourly, all under one title.
//
// Nothing is adopted where two affairs share the title that day, nor where
// none has it, which is every "Mitteilungen": those votes stay apart, because
// joining unrelated votes is worse than posting related ones separately.
func (c *Client) adoptAffairs(vs []votes.Vote) {
	for i := range vs {
		v := &vs[i]
		if v.Affair.ID != "" || v.Title == "" || v.Date.IsZero() {
			continue
		}
		found := c.listedAffairs[affairKey(v.DateString(), v.Title)]
		if len(found) != 1 {
			continue
		}
		for _, a := range found {
			log.Printf("openparldata: vote %s has no affair, taking %d from the votes of the same day and title", v.SourceID, a.id)
			c.adopted[v.SourceID] = a
			v.Affair.ID = strconv.FormatInt(a.id, 10)
			v.Affair.Number = groupingNumber(&a.id, v.SourceID)
			v.Affair.Title = a.title
			if a.title != "" && !sameHeadline(v.Title, a.title) {
				v.Title, v.Subtitle = a.title, v.Title
			}
		}
	}
}
