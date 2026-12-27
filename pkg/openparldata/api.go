package openparldata

import (
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Client implements votes.Source.
var _ votes.Source = (*Client)(nil)

// pageSize bounds a single request. The API accepts larger values, but paging
// keeps individual responses small on a body with thousands of votings.
const pageSize = 100

// memberVotePageSize covers the largest chamber in one request; the Nationalrat
// has 200 seats.
const memberVotePageSize = 500

// FetchRecent returns the most recent votings for this body, newest first.
//
// It deliberately does *not* fetch member votes or affair numbers. Those need
// two further calls per voting, and almost every voting fetched here has
// already been posted and is about to be discarded — the enrichment happens in
// GroupByAffair, which only sees what survived dedup.
func (c *Client) FetchRecent(limit int) ([]votes.Vote, error) {
	if limit <= 0 {
		return nil, nil
	}

	var out []votes.Vote
	for offset := 0; offset < limit; offset += pageSize {
		size := min(pageSize, limit-offset)

		params := url.Values{}
		params.Set("body_key", c.bodyKey)
		params.Set("sort_by", "-date")
		params.Set("limit", strconv.Itoa(size))
		params.Set("offset", strconv.Itoa(offset))

		var resp votingsResponse
		if err := c.get("/votings/", params, &resp); err != nil {
			return nil, err
		}

		for _, v := range resp.Data {
			c.rememberVoting(v)
			out = append(out, c.toVote(v))
		}

		if len(resp.Data) < size {
			break
		}
	}

	return out, nil
}

// GroupByAffair enriches the given votes and groups them by business matter and
// sitting day.
//
// Enrichment happens here rather than in FetchRecent because the affair number
// is a grouping input and the member votes are only needed for what actually
// gets posted.
func (c *Client) GroupByAffair(vs []votes.Vote) ([][]votes.Vote, error) {
	if len(vs) == 0 {
		return nil, nil
	}

	// Before completion, which needs the affair to find the rest of its votes.
	c.adoptAffairs(vs)

	complete, err := c.completeGroups(vs)
	if err != nil {
		return nil, err
	}

	for i := range complete {
		if err := c.enrich(&complete[i]); err != nil {
			return nil, err
		}
	}

	// After enrichment, because whether a detail source's verdict may be
	// published depends on the affair type that enrichment fetches.
	c.applyDetails(complete)

	// After applyDetails, because which votes need a Bulletin depends on the
	// vote type only the detail source knows.
	c.applyBulletins(complete)

	return votes.GroupByAffairAndDate(complete), nil
}

// applyBulletins fills BulletinURL for the votes whose post has to send the
// reader to the parliament's own summary because the data has no outcome.
//
// That is the Wahl business whose only recorded vote is the roll call taken
// before the ballot: nothing in this API or in the archive says who was
// elected, or whether the ballot carried at all. The Bulletin says both, in
// prose nothing extracts — the document's text field is null — so the post
// links it rather than quoting it.
//
// Two calls per such vote, and they are rare: eight businesses in the thirteen
// months to September 2026. A failure costs the link, not the post.
func (c *Client) applyBulletins(vs []votes.Vote) {
	for i := range vs {
		if !votes.IsWahlgeschaeft(vs[i]) || vs[i].Affair.ID == "" {
			continue
		}
		affairID, err := strconv.ParseInt(vs[i].Affair.ID, 10, 64)
		if err != nil {
			continue
		}
		vs[i].BulletinURL = c.bulletinURL(affairID, vs[i].Date)
	}
}

// bulletinURL returns the Bulletin of the sitting held on date, or "" when the
// affair names no such sitting or the sitting has no Bulletin filed yet.
//
// The sitting is matched on the calendar day rather than taken as the affair's
// first: a Kantonsrat business is on the agenda of sittings years apart, and
// the Bulletin of the wrong one would report somebody else's decisions.
func (c *Client) bulletinURL(affairID int64, date time.Time) string {
	if date.IsZero() {
		return ""
	}

	var meetings meetingsResponse
	if err := c.get(fmt.Sprintf("/affairs/%d/meetings", affairID), nil, &meetings); err != nil {
		log.Printf("⚠️  openparldata: could not fetch meetings for affair %d: %v", affairID, err)
		return ""
	}

	day := date.Format("2006-01-02")
	var meetingID int64
	for _, m := range meetings.Data {
		if begin := deref(m.BeginDate); len(begin) >= 10 && begin[:10] == day {
			meetingID = m.ID
			break
		}
	}
	if meetingID == 0 {
		return ""
	}

	var docs meetingDocsResponse
	if err := c.get(fmt.Sprintf("/meetings/%d/docs", meetingID), nil, &docs); err != nil {
		log.Printf("⚠️  openparldata: could not fetch documents for meeting %d: %v", meetingID, err)
		return ""
	}
	for _, d := range docs.Data {
		if deref(d.CategoryDe) == bulletinCategory {
			return deref(d.URL)
		}
	}
	return ""
}

// bulletinCategory is the body's own filing label for the sitting summary.
const bulletinCategory = "Bulletin"

// applyDetails fills in what the configured DetailSource knows and this API
// does not.
//
// The type takes precedence over type_de rather than merely filling its gaps.
// The detail source is the record type_de is derived from, it is read at post
// time rather than whenever the API last harvested — whole Kanton Zürich
// sittings arrive with a null type_de — and it knows distinctions type_de
// cannot carry, the attendance roll call and the Ausgabenbremse among them.
//
// A vote the source says nothing about keeps everything it already had, and a
// source that fails entirely costs nothing but the enrichment: the pipeline
// already refuses to publish a vote whose type it does not recognise.
func (c *Client) applyDetails(vs []votes.Vote) {
	if c.details == nil || len(vs) == 0 {
		return
	}

	voteURLs := make(map[string]string, len(vs))
	for _, v := range vs {
		if u := c.sourceURLs[v.SourceID]; u != "" {
			voteURLs[v.SourceID] = u
		}
	}

	var details map[string]VoteDetail
	if len(voteURLs) > 0 {
		var err error
		details, err = c.details.Lookup(voteURLs)
		if err != nil {
			// Partial results come back alongside the error, so this reports the
			// gap and then uses whatever did arrive.
			log.Printf("⚠️  openparldata: vote details incomplete: %v", err)
		}
	}

	// A vote the archive does not name says so (QuestionUnpublished). On a
	// motion or an initiative the chamber often votes on the committee's proposal
	// to reject it: the 170 to 1 on 14/2023 did, and bare counts under the title
	// read as support for it. A quorum or an Ausgabenbremse gets no notice. It is
	// labelled with its type and counts support for the business itself.
	for i := range vs {
		d, ok := details[vs[i].SourceID]
		if !ok {
			// Temporary guard, retired once upstream identifies the
			// Ausgabenbremse (OpenParlData GitLab #183). The API's own
			// decision arrives pre-set for binary votes, and the Ausgabenbremse
			// is one of them as far as it can tell. Without a detail entry
			// this vote's type is unverified — type_de reads an Ausgabenbremse
			// as Normal — so neither gate can be trusted to run, and the
			// verdict is withheld rather than guessed.
			vs[i].Decision = ""
			// Still posted on the API's own type, so it needs the notice as
			// much as a vote the archive leaves unnamed. During an outage the
			// archive may hold a name we could not read; bare counts would
			// mislead more than that.
			vs[i].QuestionUnpublished = ballotStatesItsOutcome(vs[i].Type)
			continue
		}
		// Assigned even when empty. A vote the detail source knows but cannot
		// label — a segment titled something nobody has mapped yet — must lose
		// the API's type rather than keep it: that is the one case where the
		// API's value is least likely to be right, and an empty type is what
		// stops the vote publishing. Votes the source says nothing about never
		// reach here.
		vs[i].Type = d.Type
		// Over the API's voting title too: where the archive names the motion,
		// that title is the same for every vote of the debate.
		if d.Subject != "" {
			vs[i].Subtitle = d.Subject
		}
		// Three independent gates, and a verdict needs them all: the business has
		// to be one an "angenommen" is honest for, the ballot has to be one
		// whose reported outcome means what it says, and the archive has to name
		// the motion. The decision says that the motion carried, never which one
		// it was: a Vorlage also collects a Ja majority for not entering into it
		// (98 to 75 on 6010) or for rejecting it (171 to 5 on 5996), and
		// "✅ Angenommen" above its title would then report the opposite. A
		// threshold vote fails the second even on a Vorlage, which passes the
		// first. They apply to the decision whatever its source: OpenParlData
		// fills it for binary Kanton Zürich votes, and an Ausgabenbremse arrives
		// as one of those.
		named := d.Subject != ""
		if !named || !affairStatesItsOutcome(vs[i].Affair.Type) || !ballotStatesItsOutcome(vs[i].Type) {
			vs[i].Decision = ""
		}
		vs[i].QuestionUnpublished = !named && ballotStatesItsOutcome(vs[i].Type)
	}
}

// completeGroups fetches the other votings of each affair already present, so a
// business matter whose earlier votes fell outside the fetch window is posted
// whole rather than truncated.
//
// Completion is confined to sitting days the caller already has. An affair can
// run for years — a Kantonsrat business matter routinely has votes from 2022 and
// 2026 — and those older votes have already been through the age guard, or were
// never eligible for it. Pulling them back in here would smuggle them past the
// only defence against re-posting history, because this runs *after* the guard.
//
// Widening a group to its own sitting day is the same scope the PARIS adapter
// gets for free by completing per session.
func (c *Client) completeGroups(vs []votes.Vote) ([]votes.Vote, error) {
	seenVote := make(map[string]bool, len(vs))
	var affairIDs []string
	// daysWanted[affairID] is the set of sitting days already in play for it.
	daysWanted := make(map[string]map[string]bool)

	for _, v := range vs {
		seenVote[v.SourceID] = true
		if v.Affair.ID == "" {
			continue
		}
		if _, ok := daysWanted[v.Affair.ID]; !ok {
			daysWanted[v.Affair.ID] = make(map[string]bool)
			affairIDs = append(affairIDs, v.Affair.ID)
		}
		daysWanted[v.Affair.ID][v.DateString()] = true
	}

	for _, affairID := range affairIDs {
		found, err := c.votingsForAffairDays(affairID, daysWanted[affairID], seenVote)
		if err != nil {
			// Non-fatal, matching the PARIS adapter: an incomplete group is
			// better than no post, and the next run retries.
			log.Printf("⚠️  openparldata: could not complete affair %s: %v", affairID, err)
			continue
		}
		vs = append(vs, found...)
	}

	return vs, nil
}

// completionMaxPages bounds the paging below. The largest Kanton Zürich affair
// currently has 90 votings; this leaves room for a budget debate several times
// that without ever looping unboundedly against a third-party API.
const completionMaxPages = 10

// votingsForAffairDays returns the affair's votings that fall on one of the
// given sitting days, marking each as seen.
//
// Two things this must not get wrong. The sort is set explicitly rather than
// inherited from the API's default: the days of interest are always the most
// recent ones, so newest-first is what makes the early exit below correct, and
// a default that changed under us would silently truncate groups. And it pages,
// because a single affair can carry more votings than one page holds — the
// largest Kanton Zürich affair already has 90 — so an unpaged call would drop
// the rest of a long debate from its post.
func (c *Client) votingsForAffairDays(affairID string, days map[string]bool, seenVote map[string]bool) ([]votes.Vote, error) {
	oldestWanted := ""
	for day := range days {
		if day != "" && (oldestWanted == "" || day < oldestWanted) {
			oldestWanted = day
		}
	}

	var found []votes.Vote
	for page := 0; page < completionMaxPages; page++ {
		params := url.Values{}
		params.Set("body_key", c.bodyKey)
		params.Set("affair_id", affairID)
		params.Set("sort_by", "-date")
		params.Set("limit", strconv.Itoa(pageSize))
		params.Set("offset", strconv.Itoa(page*pageSize))

		var resp votingsResponse
		if err := c.get("/votings/", params, &resp); err != nil {
			return nil, err
		}

		reachedOlder := false
		for _, dto := range resp.Data {
			candidate := c.toVote(dto)
			day := candidate.DateString()

			// Newest-first, so once a result predates every day we care about,
			// nothing later in the listing can be relevant either.
			if oldestWanted != "" && day != "" && day < oldestWanted {
				reachedOlder = true
				break
			}
			if seenVote[dto.ExternalID] || !days[day] {
				continue
			}
			seenVote[dto.ExternalID] = true
			c.rememberVoting(dto)
			found = append(found, candidate)
		}

		if reachedOlder || len(resp.Data) < pageSize {
			break
		}
	}

	return found, nil
}

// enrich fills in the affair number and URL and the per-member votes.
func (c *Client) enrich(v *votes.Vote) error {
	votingID, err := c.votingID(*v)
	if err != nil {
		return err
	}

	// A vote with no affair has nothing to fetch: procedural motions and
	// attendance roll calls belong to no business matter, and asking anyway
	// spends a request to be told so.
	if v.Affair.ID != "" {
		affairVotingID := votingID
		if a, ok := c.adopted[v.SourceID]; ok {
			// The API answers with no affair for the vote itself.
			affairVotingID = a.votingID
		}
		affairs, err := c.fetchAffairs(affairVotingID)
		if err != nil {
			// The fallback affair number keeps grouping correct, so this
			// degrades to a post without a business number rather than to no
			// post.
			log.Printf("⚠️  openparldata: could not fetch affair for voting %d: %v", votingID, err)
		} else if len(affairs) > 0 {
			applyAffair(v, affairs[0])
			v.Affair.Authors = c.authorsOf(affairs[0].ID)
		}
	}

	members, err := c.fetchMemberVotes(votingID)
	if err != nil {
		// Totals are reported independently, so a post without the Fraktion
		// breakdown is still correct — just less detailed.
		log.Printf("⚠️  openparldata: could not fetch member votes for voting %d: %v", votingID, err)
		return nil
	}
	v.MemberVotes = members
	return nil
}

// votingID recovers the numeric API id for a vote.
//
// The neutral model keys on the source's stable external id, because that is
// what the vote log stores and what survives across API generations. The
// numeric id is an internal handle needed only to address the sub-resources, so
// the client remembers it from the listing that produced the vote and only
// falls back to a lookup if that memory is missing.
func (c *Client) votingID(v votes.Vote) (int64, error) {
	if id, ok := c.votingIDs[v.SourceID]; ok {
		return id, nil
	}

	params := url.Values{}
	params.Set("body_key", c.bodyKey)
	params.Set("external_id", v.SourceID)
	params.Set("limit", "1")

	var resp votingsResponse
	if err := c.get("/votings/", params, &resp); err != nil {
		return 0, err
	}
	if len(resp.Data) == 0 {
		return 0, fmt.Errorf("openparldata: no voting with external_id %q", v.SourceID)
	}
	c.rememberVoting(resp.Data[0])
	return resp.Data[0].ID, nil
}

// authorsOf returns an affair's first signatories, remembering them for the
// rest of the run.
//
// The cache is what keeps this to one request per business matter: enrichment
// runs per vote, and a single Geschäft routinely carries five votes from one
// sitting — the Glattalbahn group has five — which without it would ask the
// same question five times.
//
// Authorship is enrichment, so a failure costs the names and nothing else: the
// post still carries the subject, the counts and the link.
func (c *Client) authorsOf(affairID int64) []votes.Author {
	if authors, ok := c.authors[affairID]; ok {
		return authors
	}

	authors, err := c.affairAuthors(affairID)
	if err != nil {
		log.Printf("⚠️  openparldata: could not fetch authors for affair %d: %v", affairID, err)
		// Cached as absent, so one outage is not re-tried once per vote in the
		// group. The next run starts with an empty cache and tries again.
		authors = nil
	}

	c.authors[affairID] = authors
	return authors
}

func (c *Client) fetchAffairs(votingID int64) ([]affairDTO, error) {
	var resp affairsResponse
	if err := c.get(fmt.Sprintf("/votings/%d/affairs", votingID), nil, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *Client) fetchMemberVotes(votingID int64) ([]votes.MemberVote, error) {
	params := url.Values{}
	params.Set("limit", strconv.Itoa(memberVotePageSize))

	var resp votesResponse
	if err := c.get(fmt.Sprintf("/votings/%d/votes", votingID), params, &resp); err != nil {
		return nil, err
	}

	out := make([]votes.MemberVote, 0, len(resp.Data))
	for _, m := range resp.Data {
		out = append(out, toMemberVote(m))
	}
	return out, nil
}

// verdictBearingAffairTypes are the kinds of business on which a motion that
// carried may be called "angenommen", once the archive names that motion (see
// applyDetails).
//
// It is an allowlist because the word itself is wrong elsewhere, even where Ja
// supported the business. An Einzelinitiative that carries is only
// *vorläufig unterstützt* and goes on to the Regierungsrat — the Kantonsrat's
// own record for the 17.08.2026 Sprungbeschwerde reads "Vorläufig unterstützt
// (79 Stimmen)" and lists the business as still pending, while a post calling
// it "Angenommen" would tell a reader the initiative had passed. The same holds
// for a Parlamentarische Initiative, and a Motion or Postulat is *überwiesen*
// rather than accepted.
//
// Roughly a sixth of recent Kanton Zürich votes belong to one of those, so this
// is not a corner case. Where the wording is not certain the formatters print
// the counts and claim nothing, which is what they did for every cantonal vote
// before a decision was available at all.
//
// Naming the right verb per business type would be better than silence, but the
// archive does not publish which procedural step a given vote served, and
// deriving it would be inventing an outcome — the exact thing this pipeline is
// built not to do.
var verdictBearingAffairTypes = map[string]bool{
	"Vorlage":              true,
	"Geschäftsbericht":     true,
	"Rechenschaftsbericht": true,
	"Tätigkeitsbericht":    true,
}

// affairStatesItsOutcome reports whether "angenommen"/"abgelehnt" is an honest
// label for a vote on this kind of business.
func affairStatesItsOutcome(affairType string) bool {
	return verdictBearingAffairTypes[strings.TrimSpace(affairType)]
}

// binaryBallotTypes are the ballot types whose reported outcome can be taken at
// face value, because Ja and Nein are the two sides of one question: "more Ja
// than Nein" and "the question carried" are then the same statement.
//
// It is an allowlist because the detail source's outcome cannot be trusted
// anywhere else. On a threshold vote the archive reports the question carried
// whether or not the threshold was met — measured over the 200 most recent
// Kanton Zürich votings, every quorum vote came back "yes", including an
// Einzelinitiative at 13 supporters of 180 where 60 are needed, and one at 59
// that missed by a single supporter. The affair's own state corroborates that
// threshold exactly: every one below 60 is "Erledigt", every one at or above it
// went on to the Kommission. The archive appears to derive its result from
// Ja > Nein, which is trivially true where Nein is structurally 0 — the same
// derivation this package removed from decision(), for the same reason.
//
// What makes that urgent rather than theoretical is the Ausgabenbremse. It is
// a threshold vote, needing 91 of 180, and it sits on a Vorlage, which
// verdictBearingAffairTypes does allow — so without this second gate a
// spending brake that failed would be published as "✅ Angenommen". Every
// Ausgabenbremse in that window cleared 91, so nothing wrong has gone out.
//
// Deriving the outcome ourselves is possible in principle, since the
// thresholds are fixed, but is deliberately not done here: neither source
// publishes them, and hard-coding them into an adapter is a separate decision
// with its own way of going wrong.
var binaryBallotTypes = map[string]bool{
	"Normal": true,
}

// ballotStatesItsOutcome reports whether a vote of this ballot type reports an
// outcome that means what it says. Threshold and knockout ballots do not, and
// an unrecognised type is not assumed to.
func ballotStatesItsOutcome(voteType string) bool {
	return binaryBallotTypes[strings.TrimSpace(voteType)]
}
