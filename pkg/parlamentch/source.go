package parlamentch

import (
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Client implements votes.Source.
var _ votes.Source = (*Client)(nil)

// voteDTO is one row of the Vote entity set: a single vote of the Nationalrat.
// It carries no totals; those exist only as the member rows in Voting.
type voteDTO struct {
	ID                  int64   `json:"ID"`
	RegistrationNumber  int64   `json:"RegistrationNumber"`
	BusinessNumber      int64   `json:"BusinessNumber"`
	BusinessShortNumber string  `json:"BusinessShortNumber"`
	BusinessTitle       string  `json:"BusinessTitle"`
	BillNumber          int64   `json:"BillNumber"`
	BillTitle           *string `json:"BillTitle"`
	IdLegislativePeriod int64   `json:"IdLegislativePeriod"`
	IdSession           int64   `json:"IdSession"`
	// Subject, MeaningYes and MeaningNo are served in French in every
	// language's feed since the Wintersession 2025. The final and overall
	// votes' Subjects are renamed into the post's language (subjectLabels);
	// the German posts publish the meanings as served. Subject is null on about a third of votes; none of those
	// is a final or overall vote.
	Subject    *string `json:"Subject"`
	MeaningYes *string `json:"MeaningYes"`
	MeaningNo  *string `json:"MeaningNo"`
	VoteEnd    string  `json:"VoteEnd"`
}

// votingDTO is one member's row for one vote.
type votingDTO struct {
	FirstName                 string `json:"FirstName"`
	LastName                  string `json:"LastName"`
	ParlGroupCode             string `json:"ParlGroupCode"`
	ParlGroupNameAbbreviation string `json:"ParlGroupNameAbbreviation"`
	Decision                  int    `json:"Decision"`
	DecisionText              string `json:"DecisionText"`
}

// businessDTO is the part of a Business the posts use.
type businessDTO struct {
	BusinessType     int    `json:"BusinessType"`
	BusinessTypeName string `json:"BusinessTypeName"`
}

// FetchRecent returns up to limit of the most recent votes that pass the
// subject filter, newest first, followed by any older overall or final vote
// still inside bulletinWait.
//
// Member rows are not fetched here. They are 200 per vote, and almost every
// vote fetched has already been posted and is about to be discarded; the
// enrichment happens in GroupByAffair, which only sees what survived dedup.
func (c *Client) FetchRecent(limit int) ([]votes.Vote, error) {
	if limit <= 0 {
		return nil, nil
	}

	const fields = "ID,RegistrationNumber,BusinessNumber,BusinessShortNumber,BusinessTitle,BillNumber,BillTitle,IdLegislativePeriod,IdSession,Subject,MeaningYes,MeaningNo,VoteEnd"
	var rows []voteDTO
	err := c.get("/Vote", query{
		"$filter":  c.voteFilter(),
		"$orderby": "VoteEnd desc",
		"$top":     strconv.Itoa(limit),
		"$select":  fields,
	}, &rows)
	if err != nil {
		return nil, err
	}

	// A post held for the Bulletin must still be fetched when the Bulletin
	// arrives, or when bulletinWait runs out. On a busy day the votes on
	// filed business can push it out of the newest limit, so every overall
	// and final vote of the wait is fetched as well. Only those are ever held.
	if len(c.subjects) > 0 {
		since := c.now().Add(-bulletinWait - 3*time.Hour).UTC().Format("2006-01-02T15:04:05")
		var waiting []voteDTO
		if err := c.get("/Vote", query{
			"$filter": fmt.Sprintf("Language eq '%s' and VoteEnd gt datetime'%s' and (%s)",
				c.odataLanguage(), since, strings.Join(c.subjectClauses(), " or ")),
			"$select": fields,
		}, &waiting); err != nil {
			return nil, err
		}
		have := make(map[int64]bool, len(rows))
		for _, r := range rows {
			have[r.ID] = true
		}
		for _, r := range waiting {
			if !have[r.ID] {
				have[r.ID] = true
				rows = append(rows, r)
			}
		}
	}

	out := make([]votes.Vote, 0, len(rows))
	for _, r := range rows {
		out = append(out, c.remember(r))
	}
	return out, nil
}

// remember is the vote a listing row describes, with what the row says
// beyond it kept as its label (see voteLabel). A label already kept, which
// markRepeats may have added to, is not overwritten.
func (c *Client) remember(r voteDTO) votes.Vote {
	v := c.toVote(r)
	if _, ok := c.labels[v.SourceID]; !ok {
		c.labels[v.SourceID] = voteLabel{
			registration: strconv.FormatInt(r.RegistrationNumber, 10),
			bill:         strings.TrimSpace(deref(r.BillTitle)),
			billNumber:   r.BillNumber,
			subject:      strings.TrimSpace(deref(r.Subject)),
			meaningYes:   strings.TrimSpace(deref(r.MeaningYes)),
			meaningNo:    strings.TrimSpace(deref(r.MeaningNo)),
		}
	}
	return v
}

// subjectClauses are the $filter clauses selecting the configured Subjects.
func (c *Client) subjectClauses() []string {
	clauses := make([]string, 0, len(c.subjects)+1)
	for _, s := range c.subjects {
		// OData doubles a quote to escape it, and "Vote sur l'ensemble" has one.
		lit := strings.ReplaceAll(strings.ToLower(s), "'", "''")
		clauses = append(clauses, fmt.Sprintf("startswith(tolower(Subject),'%s') eq true", lit))
	}
	return clauses
}

// voteFilter builds the $filter for FetchRecent.
func (c *Client) voteFilter() string {
	filter := fmt.Sprintf("Language eq '%s'", c.odataLanguage())
	if len(c.subjects) == 0 && !c.filedBusiness {
		return filter
	}
	clauses := c.subjectClauses()
	if c.filedBusiness {
		clauses = append(clauses, "(Subject eq null and "+filedNumberBands+")")
	}
	return filter + " and (" + strings.Join(clauses, " or ") + ")"
}

// GroupByAffair fills in each vote's member rows, totals and business type,
// and groups the votes by business and sitting day.
//
// Groups are not completed with further votes of the same business, unlike
// the other two sources. The subject filter already decides which votes of a
// business are posted, and widening a group would only pull back the article
// votes it exists to keep out.
func (c *Client) GroupByAffair(vs []votes.Vote) ([][]votes.Vote, error) {
	if len(vs) == 0 {
		return nil, nil
	}
	kept := vs[:0:0]
	for i := range vs {
		if err := c.enrich(&vs[i]); err != nil {
			return nil, err
		}
		// A vote without a Subject was fetched for being on filed business;
		// the number it was selected by is a convention, the type is the
		// service's word. Without the type there is no telling, and dropping
		// the vote would lose it for good once it ages out of the fetch
		// window, so the run fails instead and the next one asks again.
		if c.filedBusiness && strings.TrimSpace(vs[i].Subtitle) == "" {
			if vs[i].Affair.Type == "" {
				return nil, fmt.Errorf("parlamentch: vote %s: the type of business %s is unknown, so it cannot be told whether to post it", vs[i].SourceID, vs[i].Affair.Number)
			}
			if c.filedKind(vs[i]) == "" {
				continue
			}
		}
		kept = append(kept, vs[i])
	}
	vs = kept
	if len(vs) == 0 {
		return nil, nil
	}
	groups := votes.GroupByAffairAndDate(vs)
	ready := groups[:0]
	for _, g := range groups {
		if err := c.markRepeats(g); err != nil {
			return nil, err
		}
		if c.label(g) {
			ready = append(ready, g)
		}
	}
	return ready, nil
}

// voteLabel is what the listing says about a vote beyond its Subject, kept
// until the vote's group is known because whether it is worth printing
// depends on the group. See Client.label.
type voteLabel struct {
	registration string // the vote's RegistrationNumber, its VoteId in the Bulletin
	bill         string
	billNumber   int64 // which of the business's bills the vote was on; 0 when not served
	subject      string
	meaningYes   string
	meaningNo    string
	// repeated marks a vote the chamber took again, after an Ordnungsantrag
	// to repeat it, and repeat the vote that replaced it. See markRepeats.
	repeated, repeat bool
}

// plainMeanings are the ways the service says that Ja adopts the bill, in both
// the languages it has used. A vote whose Ja means exactly that needs no
// explanation; any other meaning is printed.
var plainMeanings = map[string]bool{
	"adopter le projet":    true,
	"annahme der vorlage":  true,
	"annahme des entwurfs": true,
}

var (
	// What a meaning says about the bill itself, in the three languages the
	// field has been served in. Only the bill's own noun counts: "Empfehlung
	// auf Ablehnung der Volksinitiative" is a bill adopted, not one rejected.
	reRejectsBill = regexp.MustCompile(`ablehnung (?:der vorlage|des entwurfs)|rejeter le projet|respingere il progetto`)
	reAdoptsBill  = regexp.MustCompile(`annahme (?:der vorlage|des entwurfs)|zustimmung zur vorlage|adopter le projet|approuver le projet|accogliere il progetto|accettare il progetto`)
)

// billOutcome returns what a vote on a bill did to it where its Ja stood for
// rejecting the bill, or "" for every other vote, nearly all of which put the
// bill itself to Ja.
//
// On 26.041, the Voranschlag 2027, the majority proposed to reject the draft
// in the Gesamtabstimmung: Ja won 113 to 65, the budget failed, and the card
// put ✅ beside it. Of the 4,172 Gesamt- and Schlussabstimmungen the service
// held in December 2026, six were put that way — "Antrag der Mehrheit
// (Ablehnung der Vorlage)" five times, "Proposta della maggioranza =
// respingere il progetto" once — and each put the minority's adoption to
// Nein. Both sides must be read, as in outcomeOf: a bare "Proposition de la
// majorité" says nothing, and its vote keeps the Ja result.
func billOutcome(meaningYes, meaningNo, decision string) string {
	yes, no := strings.ToLower(meaningYes), strings.ToLower(meaningNo)
	if !reRejectsBill.MatchString(yes) || reAdoptsBill.MatchString(yes) ||
		!reAdoptsBill.MatchString(no) || reRejectsBill.MatchString(no) {
		return ""
	}
	switch decision {
	case outcomeAdopted:
		return outcomeFailed
	case outcomeFailed:
		return outcomeAdopted
	}
	return ""
}

// label sets each vote's Subtitle to its Subject plus whatever a reader needs
// to tell it apart and to read its Ja correctly, and reports whether the group
// is ready to post. See bulletinWait for when it is not.
//
// The bill is named only when its business holds several. A business often
// carries more than one draft — a Volksinitiative and the indirect
// counter-proposal beside it — and the Nationalrat takes a final vote on each
// under the same Subject, so cards labelled by Subject alone cannot be told
// apart. For the usual business of a single bill the bill title only restates
// the business title at greater length, and on a card it pushed the real
// subject below four lines of it.
//
// Whether a business has several is asked of the service rather than read off
// the group, because which siblings a group still holds depends on what earlier
// runs posted and what the fetch window reached: a label that changed with them
// would leave the vote on the counter-proposal reading as the initiative
// whenever it arrived alone. See hasSeveralBills.
//
// Where the service has no title for the bill — the budget businesses never
// have one — the decree is named from the Amtliches Bulletin. See bulletin.go.
//
// The meaning of Ja is added when it is anything but "adopt the bill", because
// then the verdict is easy to misread. On the Pelz-Initiative the bill adopted
// is the one recommending that the people reject the initiative, so
// "Angenommen" on its own reads as the opposite of what happened. A vote whose
// Ja rejected the bill is marked by what became of the bill; see billOutcome.
//
// The bill is published as the service serves it, which is in the post's
// language; the Subject is renamed into it where the service has not — see
// subjectLabels.
func (c *Client) label(group []votes.Vote) bool {
	ready := true
	for i := range group {
		l := c.labels[group[i].SourceID]
		kind := c.filedKind(group[i])

		// Only an overall or final vote is looked up: the Bulletin is what
		// names its decree, states its result and gives its page.
		var b bulletinEntry
		if kind == "" {
			b = c.bulletinOf(group[i], l)
			if b.published() {
				group[i].BulletinURL = BulletinURL(c.language(), b.subject)
			}
		}

		parts := []string{}
		if group[i].Subtitle != "" {
			parts = append(parts, subjectLabel(c.language(), group[i].Subtitle))
		}
		if l.bill != "" && !strings.EqualFold(l.bill, group[i].Affair.Title) && c.hasSeveralBills(group[i].Affair.ID) {
			parts = append(parts, l.bill)
		} else if l.bill == "" && kind == "" && c.knownToHaveSeveralBills(group[i].Affair.ID) {
			title := decreeTitle(c.language(), b.heading)
			if title == "" && !b.published() && c.mayWait(group[i]) {
				ready = false
			}
			if title == "" && l.billNumber > 0 {
				title = billFallback(c.language(), l.billNumber)
			}
			if title != "" {
				parts = append(parts, title)
			}
		}
		sub := strings.Join(parts, ": ")
		if l.repeat {
			sub += " " + repeatLabels[c.language()]
		}
		if kind != "" {
			// What the vote did to the business is stated as its verdict, and
			// what Ja stood for below the title: the verdict alone
			// reads as a contradiction where Ja was a proposal to reject.
			// Where the meanings cannot be read there is no verdict, and the
			// meaning is printed as served, plain ones included, since it is
			// then all that says what the counts decided.
			group[i].Subtitle = strings.TrimSpace(sub)
			yes := yesLabels[c.language()] + ": "
			group[i].Outcome = outcomeOf(kind, l.meaningYes, l.meaningNo, group[i].Decision)
			if group[i].Outcome != "" {
				group[i].Question = yes + jaPhrase(c.language(), kind, l.meaningYes)
				continue
			}
			group[i].Decision = ""
			if l.meaningYes != "" {
				group[i].Question = yes + l.meaningYes
			}
			continue
		}
		if l.meaningYes != "" && !plainMeanings[strings.ToLower(l.meaningYes)] {
			sub += " (" + yesLabels[c.language()] + ": " + l.meaningYes + ")"
		}
		// The meaning in brackets says what Ja stood for; the verdict says
		// what became of the bill, so the two agree at a glance.
		group[i].Outcome = billOutcome(l.meaningYes, l.meaningNo, group[i].Decision)
		group[i].Subtitle = strings.TrimSpace(sub)
		// Selected by its Subject, so it is one of the few votes of its
		// business that are posted, and the post says how many are not.
		group[i].Affair.VoteCount = c.voteCount(group[i].Affair.ID)

		// The Bulletin's count is the check on the reading above. Where it
		// disagrees, or is not out yet for a vote whose reading needed one, the
		// post waits for it.
		if !c.resultConfirmed(group[i], b) && c.mayWait(group[i]) {
			ready = false
		}
	}
	shareBulletinURL(group)
	return ready
}

// bulletinOf looks a vote up in the Bulletin. A failed lookup is logged and
// read as "not published yet", which at worst holds the post until
// bulletinWait has passed.
func (c *Client) bulletinOf(v votes.Vote, l voteLabel) bulletinEntry {
	b, err := c.bulletinFor(l.registration)
	if err != nil {
		log.Printf("⚠️  parlamentch: could not read the Bulletin for vote %s: %v", v.SourceID, err)
		return bulletinEntry{}
	}
	// How long the Bulletin takes is not documented; these lines measure it.
	if !v.Date.IsZero() {
		state := "not in the Bulletin yet"
		if b.published() {
			state = "in the Bulletin"
		}
		log.Printf("ℹ️  parlamentch: vote %s (%s) is %s, %s after the vote",
			v.SourceID, v.Affair.Number, state, c.now().Sub(v.Date).Round(time.Minute))
	}
	return b
}

// resultConfirmed reports whether the Bulletin's count agrees with the vote's,
// read the way billOutcome reads it: for and against the bill are Ja and Nein,
// or Nein and Ja where Ja stood for rejecting it. A vote read that way is held
// until the Bulletin confirms it, since the reading rests on hand-typed
// meanings; any other vote goes out when the Bulletin is not out yet.
func (c *Client) resultConfirmed(v votes.Vote, b bulletinEntry) bool {
	if !b.published() || !b.resultKnown {
		return v.Outcome == ""
	}
	if v.Yes == nil || v.No == nil {
		return true
	}
	forBill, against := *v.Yes, *v.No
	if v.Outcome != "" {
		forBill, against = against, forBill
	}
	if forBill == b.forBill && against == b.against {
		return true
	}
	log.Printf("⚠️  parlamentch: vote %s counts %d for and %d against the bill, the Bulletin %d and %d",
		v.SourceID, forBill, against, b.forBill, b.against)
	return false
}

// bulletinWait is how long a post waits for the Bulletin: for the decree's
// title where the service has none, and for the count of a vote whose Ja
// rejected the bill. After it, the post goes out as well as it can be read
// without: the decree named by number ("Vorlage 2"), the count read from the
// meanings.
//
// The Bulletin is published some hours after a sitting; a day and a half
// covers a sitting that ends late into the next day's, and keeps a post from
// arriving after the debate it reports has moved on to the other chamber.
const bulletinWait = 36 * time.Hour

// mayWait reports whether a vote's post may still wait for the Bulletin.
func (c *Client) mayWait(v votes.Vote) bool {
	if v.Date.IsZero() {
		return false
	}
	if c.now().Sub(v.Date) < bulletinWait {
		log.Printf("⏳ parlamentch: holding %s %s for the Bulletin", v.Affair.Number, v.SourceID)
		return true
	}
	log.Printf("⚠️  parlamentch: %s %s posted without the Bulletin, %s after the vote", v.Affair.Number, v.SourceID, bulletinWait)
	return false
}

// shareBulletinURL gives every vote of a group the same Bulletin page, the one
// most of them are in: a post links one page, and GroupLinks takes it from
// whichever vote comes first, which may not have been found.
func shareBulletinURL(group []votes.Vote) {
	counts := map[string]int{}
	best := ""
	for _, v := range group {
		if v.BulletinURL == "" {
			continue
		}
		counts[v.BulletinURL]++
		if counts[v.BulletinURL] > counts[best] {
			best = v.BulletinURL
		}
	}
	if best == "" {
		return
	}
	for i := range group {
		group[i].BulletinURL = best
	}
}

// voteCount is how many votes the Nationalrat has taken on a business, in all
// its sessions, or 0 when the service cannot say. A failure costs the post its
// SelectionLine, not the post.
func (c *Client) voteCount(affairID string) int {
	id, err := strconv.ParseInt(affairID, 10, 64)
	if err != nil {
		return 0
	}
	if n, ok := c.voteCounts[id]; ok {
		return n
	}
	n, err := c.count("/Vote", fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id))
	if err != nil {
		log.Printf("⚠️  parlamentch: could not count the votes on business %d: %v", id, err)
		// Remembered, so the group's other votes do not each wait out the
		// retries again for a line the post can do without.
		c.voteCounts[id] = 0
		return 0
	}
	c.voteCounts[id] = n
	return n
}

// hasSeveralBills reports whether a business holds more than one bill, which
// is whether any of its votes belongs to a bill numbered above the first.
//
// When the service cannot say, it answers true. The two mistakes are not
// symmetric: a bill named needlessly costs a longer label, while one left out
// where it was needed leaves two cards on the same business that nothing
// tells apart.
func (c *Client) hasSeveralBills(affairID string) bool {
	id, err := strconv.ParseInt(affairID, 10, 64)
	if err != nil {
		return false
	}
	if several, ok := c.multiBill[id]; ok {
		return several
	}
	n, err := c.count("/Vote", fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d and BillNumber gt 1", c.odataLanguage(), id))
	if err != nil {
		log.Printf("⚠️  parlamentch: could not count the bills of business %d, naming the bill: %v", id, err)
		return true
	}
	c.multiBill[id] = n > 0
	return n > 0
}

// knownToHaveSeveralBills is hasSeveralBills without its benefit of the doubt.
// A bill without a title is named only where the service confirms there is
// another to tell it from: "Vorlage 1" on the only bill of a business would
// suggest a second that does not exist.
func (c *Client) knownToHaveSeveralBills(affairID string) bool {
	if !c.hasSeveralBills(affairID) {
		return false
	}
	id, _ := strconv.ParseInt(affairID, 10, 64)
	_, counted := c.multiBill[id]
	return counted
}

// enrich reads one vote's member rows and derives everything that rests on
// them.
func (c *Client) enrich(v *votes.Vote) error {
	var rows []votingDTO
	err := c.get("/Voting", query{
		"$filter": fmt.Sprintf("Language eq '%s' and IdVote eq %s", c.odataLanguage(), v.SourceID),
		"$select": "FirstName,LastName,ParlGroupCode,ParlGroupNameAbbreviation,Decision,DecisionText",
	}, &rows)
	if err != nil {
		return err
	}
	c.applyMemberVotes(v, rows)

	if id, err := strconv.ParseInt(v.Affair.ID, 10, 64); err == nil {
		v.Affair.Type = c.businessType(id)
		a := c.authorshipOf(id)
		v.Affair.Authors, v.Affair.Fraktion, v.Affair.Canton = a.authors, a.fraktion, a.canton
	}
	return nil
}

// applyMemberVotes sets a vote's member list, totals and decision from its
// member rows.
//
// The totals are counted from the member rows, which the votes package
// otherwise forbids. Here there is nothing else to take them from: the Vote
// entity carries no counts, and the member rows are the record — the
// Parlamentsdienste's own published tally is the same count of the same rows.
// So the completeness gate passes by construction, and what it guards against
// elsewhere is guarded here, against the one number that does not come from
// these rows: the chamber's seats. Every vote has a row for every seat, the
// President's included, so a response with fewer is a partial snapshot and
// would publish a wrong result with a confident verdict. It is refused, as is a
// row this adapter cannot classify.
func (c *Client) applyMemberVotes(v *votes.Vote, rows []votingDTO) {
	if len(rows) != Seats {
		// Not published yet, cut short, or a vacant seat. Leaving the type
		// empty refuses the vote loudly rather than posting a tally that
		// cannot be checked; a vacancy is rare and short enough to be worth
		// a red run over a wrong post.
		log.Printf("⚠️  parlamentch: vote %s has %d member rows for %d seats", v.SourceID, len(rows), Seats)
		v.Type = ""
		return
	}

	var ja, nein, enth, abw int
	members := make([]votes.MemberVote, 0, len(rows))
	for _, r := range rows {
		choice, counted := choiceFor(r.Decision)
		if !counted {
			continue
		}
		if choice == "" {
			// A decision code nobody has mapped. Guessing which bucket it
			// belongs in would misstate a tally; refusing the vote fails the
			// run and links it, so somebody looks.
			log.Printf("⚠️  parlamentch: vote %s has unknown decision %d (%q) for %s %s",
				v.SourceID, r.Decision, r.DecisionText, r.FirstName, r.LastName)
			v.Type = ""
			return
		}
		switch choice {
		case "Ja":
			ja++
		case "Nein":
			nein++
		case "Enthaltung":
			enth++
		case "Abwesend":
			abw++
		}
		members = append(members, votes.MemberVote{
			Name:     strings.TrimSpace(r.FirstName + " " + r.LastName),
			Fraktion: c.fraktionLabel(r.ParlGroupCode, r.ParlGroupNameAbbreviation),
			Choice:   choice,
		})
	}

	v.MemberVotes = members
	v.Yes, v.No, v.Abstention, v.Absent = &ja, &nein, &enth, &abw
	v.Decision = decisionFor(ja, nein)
}

// choiceFor maps the service's decision code onto the formatters' vocabulary.
// counted is false for a row that belongs in no column; choice is "" for a
// code nobody has mapped.
func choiceFor(decision int) (choice string, counted bool) {
	switch decision {
	case 1:
		return "Ja", true
	case 2:
		return "Nein", true
	case 3:
		return "Enthaltung", true
	// 5 "Hat nicht teilgenommen" and 6 "Entschuldigt gemäss Art. 57 Abs. 4".
	// The service keeps the two apart; the table has one column for both.
	case 5, 6:
		return "Abwesend", true
	// 7 "Die Präsidentin/der Präsident stimmt nicht". The chair is in the room
	// and votes only to break a tie, so filing them as absent would be wrong
	// and as an abstention would be worse. They are left out of the count, as
	// the Nationalrat's own tally leaves them out.
	case 7:
		return "", false
	}
	return "", true
}

// decisionFor states the outcome of a final or overall vote, which the
// service does not publish.
//
// It is derived, which the formatters otherwise refuse to do, and it is safe
// for exactly the votes this adapter is configured to fetch. A Gesamt- or
// Schlussabstimmung is decided by a simple majority of the votes cast, Ja is
// always "adopt the bill", and a tie is broken by the chair, whose vote then
// appears as a row. Votes that need more than a majority of those voting — the
// Ausgabenbremse and the Dringlichkeitsklausel — are taken under their own
// subjects and never reach here. An unbroken tie states nothing.
func decisionFor(ja, nein int) string {
	switch {
	case ja > nein:
		return "angenommen"
	case nein > ja:
		return "abgelehnt"
	}
	return ""
}

// fraktionLabel returns the table label for a member's group, in the post's
// language; see fraktionLabels. The keys are the service's group codes, which
// are stable across legislatures and languages.
//
// A code nobody has mapped falls back to the service's own abbreviation, minus
// the "Fraktion " (or "Groupe ", "Gruppo ") it opens with: a new group should
// appear under its official short name rather than vanish from the table.
func (c *Client) fraktionLabel(code, abbreviation string) string {
	if label, ok := fraktionLabels[c.language()][code]; ok {
		return label
	}
	for _, word := range []string{"Fraktion ", "Groupe ", "Gruppo "} {
		if rest, ok := strings.CutPrefix(abbreviation, word); ok {
			return rest
		}
	}
	if abbreviation != "" {
		return abbreviation
	}
	return code
}

// businessType returns the kind of business ("Geschäft des Bundesrates",
// "Parlamentarische Initiative"), or "" when it cannot be fetched. A failure
// costs the label, not the post.
func (c *Client) businessType(id int64) string {
	if t, ok := c.businessTypes[id]; ok {
		return t
	}
	var b businessDTO
	if err := c.getOne(fmt.Sprintf("/Business(ID=%d,Language='%s')", id, c.odataLanguage()), query{
		"$select": "BusinessType,BusinessTypeName",
	}, &b); err != nil {
		log.Printf("⚠️  parlamentch: could not fetch business %d: %v", id, err)
		return ""
	}
	t := strings.TrimSpace(b.BusinessTypeName)
	c.businessTypes[id] = t
	if b.BusinessType != 0 {
		c.businessCodes[id] = b.BusinessType
	}
	return t
}

// toVote maps a Vote row. Totals and member votes are filled in later, by
// enrich.
func (c *Client) toVote(r voteDTO) votes.Vote {
	id := strconv.FormatInt(r.ID, 10)
	affairURL := BusinessURL(c.language(), r.BusinessNumber)
	title := strings.TrimSpace(r.BusinessTitle)
	registration := ""
	if r.RegistrationNumber > 0 {
		registration = strconv.FormatInt(r.RegistrationNumber, 10)
	}
	protocol := ""
	if r.IdLegislativePeriod > 0 {
		protocol = ProtocolURL(r.IdLegislativePeriod, r.RegistrationNumber)
	}

	return votes.Vote{
		SourceID:     id,
		Jurisdiction: c.jurisdiction.Key,
		Body:         c.jurisdiction.ShortName,
		Language:     c.jurisdiction.Language,
		SessionID:    strconv.FormatInt(r.IdSession, 10),
		Sequence:     strconv.FormatInt(r.RegistrationNumber, 10),
		Number:       registration,
		Date:         parseODataDate(r.VoteEnd),
		Title:        title,
		Subtitle:     strings.TrimSpace(deref(r.Subject)),
		// Every vote this adapter is configured to fetch is a plain Ja/Nein
		// ballot decided by a simple majority — see decisionFor.
		Type:        "Normal",
		SourceURL:   affairURL,
		GroupURL:    affairURL,
		ArchiveURL:  protocol,
		Attribution: AttributionFor(c.language()),
		Affair: votes.Affair{
			Number: r.BusinessShortNumber,
			Title:  title,
			ID:     strconv.FormatInt(r.BusinessNumber, 10),
			URL:    affairURL,
		},
	}
}

// deref reads a nullable string, treating null as empty.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Seats is the Nationalrat's size, fixed by Art. 149 of the Federal
// Constitution.
const Seats = 200

// BusinessURL is the business's page in Curia Vista, the durable link for
// every vote taken on it, in the post's language.
//
// Only the language segment changes: the site serves the French and Italian
// page under /fr/ and /it/ at the same German path.
func BusinessURL(l votes.Language, businessNumber int64) string {
	return fmt.Sprintf("https://www.parlament.ch/%s/ratsbetrieb/suche-curia-vista/geschaeft?AffairId=%d", urlLanguages[l.OrGerman()], businessNumber)
}

// ProtocolURL is a vote's Abstimmungsprotokoll: the Parlamentsdienste's PDF of
// the tally and every member's vote, headed "Ref." with the vote's
// RegistrationNumber. It is built rather than looked up, because the service
// names no document for it; the path is the one parlament.ch links from the
// Amtliches Bulletin, and the file is there within seconds of the vote closing.
func ProtocolURL(legislativePeriod, registrationNumber int64) string {
	return fmt.Sprintf("https://www.parlament.ch/poly/Abstimmung/%d/out/vote_%d_%d.pdf", legislativePeriod, legislativePeriod, registrationNumber)
}
