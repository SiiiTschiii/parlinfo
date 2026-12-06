package parlamentch

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// A vote the Nationalrat takes twice. When a member moves that a vote be
// repeated — "Ordnungsantrag Matter (Wiederholen der Gesamtabstimmung)" on
// 25.060, 08.09.2025 — and the chamber agrees, it votes again, and the second
// vote replaces the first: the minutes go on "Wir wiederholen also die
// Gesamtabstimmung". Both votes pass the subject filter and land in one group,
// labelled alike, so the card showed two Gesamtabstimmungen with different
// counts and nothing to say which one stood.
//
// The Ordnungsantrag itself is in the service, on the same business, with the
// repetition in its subject. It is the evidence used: two consecutive votes
// alike and an adopted Ordnungsantrag to repeat between them. Two votes alike
// without one, or with one the chamber rejected or whose outcome cannot be
// read, are left as they are. On 24.314 (28.04.2026) the chamber did vote
// twice with the same meanings, and the vote between was recorded with
// neither a business nor a subject; nothing in the service says the second
// replaced the first.
//
// An Ordnungsantrag is also filed on the placeholder business 00.000, in
// French, naming the business in its subject: "Motion d'ordre Marti Samira
// (répéter le vote sur l'objet 25. 059)" on 02.10.2026. The vote it repeated
// there, 38971, was recorded with no bill, so it is not alike any vote; it is
// paired with the earlier vote of the same subject its members voted most
// like — the Pelz-Initiative's decree, 163 of 200 members the same, against
// 75 for the counter-proposal's law — and takes that vote's bill. Where no
// earlier vote stands out that clearly, nothing is paired.

// repeatOrderDTO is a vote on an Ordnungsantrag, as far as markRepeats reads it.
type repeatOrderDTO struct {
	ID      int64   `json:"ID"`
	Subject *string `json:"Subject"`
	VoteEnd string  `json:"VoteEnd"`
}

// isRepeatOrder reports whether a vote's subject is a motion to repeat a vote,
// in the forms the service holds: "Wiederholen der Gesamtabstimmung",
// "Wiederholung der Abstimmung", "Abstimmung … wiederholen".
func isRepeatOrder(subject string) bool {
	s := strings.ToLower(subject)
	return strings.Contains(s, "wiederhol") || strings.Contains(s, "répét") || strings.Contains(s, "ripet")
}

// businessOrderNumber is the placeholder business the service files an
// Ordnungsantrag on when it does not file it on the business it concerns:
// 00.000, BusinessNumber 1.
const businessOrderNumber = 1

// namesBusiness reports whether an Ordnungsantrag's subject names the
// business, as "25.059" or, typed by hand, "25. 059".
func namesBusiness(subject, number string) bool {
	return number != "" && strings.Contains(strings.Join(strings.Fields(subject), ""), number)
}

// Agreement a repetition without a bill must reach with the vote it is paired
// with, as the share of members who voted the same in both: at least
// minRepeatAgreement, and minRepeatMargin above any other candidate.
const (
	minRepeatAgreement = 0.6
	minRepeatMargin    = 0.25
)

// agreement is the share of members of b who voted as they did in a, of those
// who took part in both by name.
func agreement(a, b votes.Vote) float64 {
	choice := make(map[string]string, len(a.MemberVotes))
	for _, m := range a.MemberVotes {
		choice[m.Name] = m.Choice
	}
	var both, same int
	for _, m := range b.MemberVotes {
		if c, ok := choice[m.Name]; ok {
			both++
			if c == m.Choice {
				same++
			}
		}
	}
	if both == 0 {
		return 0
	}
	return float64(same) / float64(both)
}

// markRepeats marks, in a group, each vote that a later vote alike replaced
// after an Ordnungsantrag to repeat it, and the vote that replaced it. Votes
// are alike when they share subject, bill number and title, and both
// meanings; only consecutive ones pair, so an order between the second and
// third of three votes alike replaces the second alone. A vote without a bill
// is paired as the comment at the top describes.
//
// A group with neither two votes alike nor a vote without a bill after one
// with costs no request.
func (c *Client) markRepeats(group []votes.Vote) error {
	order := byTime(group)
	// A vote without a bill whose original was posted in an earlier run has
	// nothing in its group to be paired with: the votes already posted are
	// dropped before grouping. The day's earlier votes on the business are
	// read back for it, to be matched against, not posted.
	if c.lacksCandidates(group, order) {
		earlier, err := c.dayVotes(group)
		if err != nil {
			return err
		}
		if len(earlier) > 0 {
			group = append(earlier, group...)
			order = byTime(group)
		}
	}

	pairs, loose := c.alikePairs(group, order), c.unnamedVotes(group, order)
	if len(pairs) == 0 && len(loose) == 0 {
		return nil
	}
	orders, err := c.repeatOrders(group)
	if err != nil {
		return err
	}
	r := repeats{c: c, group: group, orders: orders, used: map[int64]bool{}}
	for _, p := range pairs {
		order, err := r.between(p[0], p[1])
		if err != nil {
			return err
		}
		if order != 0 {
			r.mark(p[0], p[1], order)
		}
	}
	for _, j := range loose {
		if err := r.pairUnnamed(order, j); err != nil {
			return err
		}
	}
	return nil
}

// byTime is the indices of a group's votes in the order they were taken.
func byTime(group []votes.Vote) []int {
	order := make([]int, len(group))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return group[order[a]].Date.Before(group[order[b]].Date) })
	return order
}

// lacksCandidates reports whether the group holds a vote without a bill and
// no earlier vote of its subject that names one.
func (c *Client) lacksCandidates(group []votes.Vote, order []int) bool {
	for _, j := range order {
		if l := c.labels[group[j].SourceID]; l.subject != "" && l.billNumber <= 0 && len(c.namedBefore(group, order, j)) == 0 {
			return true
		}
	}
	return false
}

// dayVotes are the votes on the group's business that day, of a subject one
// of its votes has, that are not in the group and name a bill, with their
// member rows: the context lacksCandidates asks for.
func (c *Client) dayVotes(group []votes.Vote) ([]votes.Vote, error) {
	day := group[0].Date.Format("2006-01-02")
	next := group[0].Date.AddDate(0, 0, 1).Format("2006-01-02")
	var rows []voteDTO
	if err := c.get("/Vote", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %s and VoteEnd ge datetime'%sT00:00:00' and VoteEnd lt datetime'%sT00:00:00'", c.odataLanguage(), group[0].Affair.ID, day, next),
		"$select": "ID,RegistrationNumber,BusinessNumber,BusinessShortNumber,BusinessTitle,BillNumber,BillTitle,IdLegislativePeriod,IdSession,Subject,MeaningYes,MeaningNo,VoteEnd",
	}, &rows); err != nil {
		return nil, fmt.Errorf("parlamentch: business %s: reading the day's votes: %w", group[0].Affair.Number, err)
	}
	in, subjects := map[string]bool{}, map[string]bool{}
	for _, v := range group {
		in[v.SourceID] = true
		subjects[c.labels[v.SourceID].subject] = true
	}
	var out []votes.Vote
	for _, r := range rows {
		if strconv.FormatInt(r.BusinessNumber, 10) != group[0].Affair.ID {
			continue
		}
		v := c.remember(r)
		if l := c.labels[v.SourceID]; in[v.SourceID] || !subjects[l.subject] || l.billNumber <= 0 {
			continue
		}
		if err := c.enrich(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// alikePairs are the group's votes, by index, each with the next vote alike
// after it.
func (c *Client) alikePairs(group []votes.Vote, order []int) [][2]int {
	alike := func(i, j int) bool {
		a, b := c.labels[group[i].SourceID], c.labels[group[j].SourceID]
		return a.subject != "" && a.subject == b.subject && a.billNumber == b.billNumber && a.bill == b.bill &&
			a.meaningYes == b.meaningYes && a.meaningNo == b.meaningNo
	}
	var pairs [][2]int
	for a, i := range order {
		for _, j := range order[a+1:] {
			if alike(i, j) && group[j].Date.After(group[i].Date) {
				pairs = append(pairs, [2]int{i, j})
				break
			}
		}
	}
	return pairs
}

// unnamedVotes are the group's votes recorded with no bill after a vote of
// their subject that names one: each may repeat any such vote, and which, the
// members' votes decide (repeats.pairUnnamed).
func (c *Client) unnamedVotes(group []votes.Vote, order []int) []int {
	var out []int
	for _, j := range order {
		if l := c.labels[group[j].SourceID]; l.subject != "" && l.billNumber <= 0 && len(c.namedBefore(group, order, j)) > 0 {
			out = append(out, j)
		}
	}
	return out
}

// namedBefore are the votes of j's subject before it that name a bill and
// were not replaced themselves.
func (c *Client) namedBefore(group []votes.Vote, order []int, j int) []int {
	l := c.labels[group[j].SourceID]
	var out []int
	for _, i := range order {
		k := c.labels[group[i].SourceID]
		if i != j && k.subject == l.subject && k.billNumber > 0 && !k.repeated && group[i].Date.Before(group[j].Date) {
			out = append(out, i)
		}
	}
	return out
}

// repeats marks the repetitions in one group against the day's
// Ordnungsanträge. Each order repeats one vote: used holds those a pairing
// has taken, so a vote after a repetition is not paired by the same order
// with another bill's vote.
type repeats struct {
	c      *Client
	group  []votes.Vote
	orders []repeatOrderDTO
	used   map[int64]bool
}

// between is the ID of an adopted Ordnungsantrag to repeat a vote, not yet
// used, taken between votes first and second, or 0 where there is none.
func (r repeats) between(first, second int) (int64, error) {
	from, to := r.group[first].Date, r.group[second].Date
	for _, o := range r.orders {
		if at := parseODataDate(o.VoteEnd); r.used[o.ID] || !at.After(from) || !at.Before(to) {
			continue
		}
		adopted, err := r.c.adopted(o.ID)
		if err != nil {
			return 0, fmt.Errorf("parlamentch: business %s: reading Ordnungsantrag %d: %w", r.group[0].Affair.Number, o.ID, err)
		}
		if adopted {
			return o.ID, nil
		}
	}
	return 0, nil
}

// mark records that second replaced first under the given order, giving
// second first's bill where the service recorded it without one.
func (r repeats) mark(first, second int, order int64) {
	r.used[order] = true
	a, b := r.c.labels[r.group[first].SourceID], r.c.labels[r.group[second].SourceID]
	a.repeated, b.repeat = true, true
	if b.billNumber <= 0 {
		b.billNumber, b.bill = a.billNumber, a.bill
	}
	r.c.labels[r.group[first].SourceID], r.c.labels[r.group[second].SourceID] = a, b
}

// pairUnnamed pairs vote j, recorded without a bill, with the earlier vote of
// its subject an adopted Ordnungsantrag separates it from and its members
// voted most like, where that one stands out clearly enough; see
// minRepeatAgreement.
func (r repeats) pairUnnamed(order []int, j int) error {
	best, bestOrder, bestScore, second := -1, int64(0), 0.0, 0.0
	for _, i := range r.c.namedBefore(r.group, order, j) {
		o, err := r.between(i, j)
		if err != nil {
			return err
		}
		if o == 0 {
			continue
		}
		switch score := agreement(r.group[i], r.group[j]); {
		case score > bestScore:
			best, bestOrder, bestScore, second = i, o, score, bestScore
		case score > second:
			second = score
		}
	}
	if best >= 0 && bestScore >= minRepeatAgreement && bestScore-second >= minRepeatMargin {
		r.mark(best, j, bestOrder)
	}
	return nil
}

// repeatOrders are the Ordnungsanträge to repeat a vote of the group's
// business on its day: those filed on the business, and those filed on 00.000
// that name it.
func (c *Client) repeatOrders(group []votes.Vote) ([]repeatOrderDTO, error) {
	day := group[0].Date.Format("2006-01-02")
	next := group[0].Date.AddDate(0, 0, 1).Format("2006-01-02")
	var own, placeholder []repeatOrderDTO
	// Asked in German whatever the jurisdiction's language: a vote's ID is
	// the same in every language, and its subject is typed once, in whichever
	// language the member moved it.
	if err := c.get("/Vote", query{
		"$filter": fmt.Sprintf("Language eq 'DE' and BusinessNumber eq %s and VoteEnd ge datetime'%sT00:00:00' and VoteEnd lt datetime'%sT00:00:00'", group[0].Affair.ID, day, next),
		"$select": "ID,Subject,VoteEnd",
	}, &own); err != nil {
		return nil, fmt.Errorf("parlamentch: business %s: reading its Ordnungsanträge: %w", group[0].Affair.Number, err)
	}
	if err := c.get("/Vote", query{
		"$filter": fmt.Sprintf("Language eq 'DE' and BusinessNumber eq %d and VoteEnd ge datetime'%sT00:00:00' and VoteEnd lt datetime'%sT00:00:00'", businessOrderNumber, day, next),
		"$select": "ID,Subject,VoteEnd",
	}, &placeholder); err != nil {
		return nil, fmt.Errorf("parlamentch: business %s: reading the day's Ordnungsanträge: %w", group[0].Affair.Number, err)
	}
	var out []repeatOrderDTO
	for _, o := range own {
		if isRepeatOrder(deref(o.Subject)) {
			out = append(out, o)
		}
	}
	for _, o := range placeholder {
		if isRepeatOrder(deref(o.Subject)) && namesBusiness(deref(o.Subject), group[0].Affair.Number) {
			out = append(out, o)
		}
	}
	return out, nil
}

// adopted reports whether a vote had more Ja than Nein, counted from its
// member rows. A vote the rows do not decide counts as not adopted.
func (c *Client) adopted(voteID int64) (bool, error) {
	ja, err := c.count("/Voting", fmt.Sprintf("Language eq 'DE' and IdVote eq %d and Decision eq 1", voteID))
	if err != nil {
		return false, err
	}
	nein, err := c.count("/Voting", fmt.Sprintf("Language eq 'DE' and IdVote eq %d and Decision eq 2", voteID))
	if err != nil {
		return false, err
	}
	return ja > nein, nil
}

// standing is the group without the votes a repetition replaced.
func (c *Client) standing(group []votes.Vote) []votes.Vote {
	out := group[:0:0]
	for _, v := range group {
		if !c.labels[v.SourceID].repeated {
			out = append(out, v)
		}
	}
	return out
}
