package parlamentch

import (
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Staenderat serves the Ständerat's overall and final votes.
//
// The chamber's votes are in no structured feed: the service's Vote and Voting
// sets hold the Nationalrat alone. Each vote is published as an
// Abstimmungsprotokoll instead, a PDF with the tally and every member's vote,
// within a minute of the vote. The Amtliches Bulletin's Transcript rows name
// each vote by its VoteId, which is the protocol's file name, so the Bulletin
// is how votes are found and the protocol is what is posted.
//
// It implements votes.Source, votes.SummarySource and votes.ProcessSource.
// The status card is the bill's path through both chambers (see billPath),
// or a motion's or postulate's (see filedPath), drawn from the Ständerat's
// side.
// It holds a Client rather than embedding one so that no Nationalrat method
// is promoted onto it by accident.
type Staenderat struct {
	c *Client
	// protocolBase is where the protocols are served; see SRProtocolURL.
	protocolBase string

	// candidates holds what the Bulletin said about each vote FetchRecent
	// returned, by SourceID, for GroupByAffair.
	candidates map[string]srCandidate
	// roster is everyone who sat in the Ständerat over the window fetched,
	// read once per run. See rosterAt.
	roster []srSeat
	// titles caches each business's title in the post's language.
	titles map[int64]string
	// several caches whether a business holds more than one numbered bill.
	several map[int64]bool
	// counts caches how many votes the chamber has taken on a business.
	counts map[int64]int
}

var (
	_ votes.Source            = (*Staenderat)(nil)
	_ votes.SummarySource     = (*Staenderat)(nil)
	_ votes.ProcessSource     = (*Staenderat)(nil)
	_ votes.BillProcessSource = (*Staenderat)(nil)
)

// DefaultSRProtocolBase is the path the Ständerat's protocols are served
// under.
const DefaultSRProtocolBase = "https://www.parlament.ch/poly/AbstimmungSR"

// NewStaenderat builds a source for the Ständerat, labelled in the
// jurisdiction's language.
func NewStaenderat(jurisdiction votes.Jurisdiction) *Staenderat {
	c := New(jurisdiction)
	c.council = CouncilStaenderat
	return &Staenderat{
		c:            c,
		protocolBase: DefaultSRProtocolBase,
		candidates:   map[string]srCandidate{},
		titles:       map[int64]string{},
		several:      map[int64]bool{},
		counts:       map[int64]int{},
	}
}

// SetBaseURL points the OData client at another host, for tests.
func (s *Staenderat) SetBaseURL(u string) { s.c.SetBaseURL(u) }

// SetProtocolBase points the protocol downloads at another host, for tests.
func (s *Staenderat) SetProtocolBase(u string) {
	s.protocolBase = strings.TrimSuffix(u, "/")
	s.c.SetSRProtocolBase(u)
}

// Jurisdiction returns the body this source serves.
func (s *Staenderat) Jurisdiction() votes.Jurisdiction { return s.c.Jurisdiction() }

// Summary is the business's summary, as for the Nationalrat: it describes the
// business, whichever chamber voted.
func (s *Staenderat) Summary(group []votes.Vote) (*votes.Summary, error) {
	return s.c.Summary(group)
}

// SRProtocolURL is a Ständerat vote's Abstimmungsprotokoll. The path is the
// one parlament.ch's Bulletin links each vote to (its resource
// brandingPolyVoteSrPdfLinkFormat); the service names no document for it.
func SRProtocolURL(legislativePeriod, voteID int64) string {
	return srProtocolURL(DefaultSRProtocolBase, legislativePeriod, voteID)
}

func srProtocolURL(base string, legislativePeriod, voteID int64) string {
	return fmt.Sprintf("%s/%d/out/Abstimmung_%d_%d.pdf", base, legislativePeriod, legislativePeriod, voteID)
}

// transcriptDTO is the part of a Bulletin row that names a vote.
type transcriptDTO struct {
	ID                      string `json:"ID"`
	VoteID                  string `json:"VoteId"`
	IdSession               string `json:"IdSession"`
	MeetingDate             string `json:"MeetingDate"`
	VoteBusinessNumber      int64  `json:"VoteBusinessNumber"`
	VoteBusinessShortNumber string `json:"VoteBusinessShortNumber"`
	VoteBusinessTitle       string `json:"VoteBusinessTitle"`
}

// srCandidate is what GroupByAffair needs of a vote beyond votes.Vote.
type srCandidate struct {
	legislature, voteID int64
}

// srCandidateFilter selects the Bulletin's Ständerat vote rows that may be an
// overall or final vote. The Bulletin does not say which a vote is — the
// protocol's Gegenstand does — but the filter has to sit in front of the fetch
// window: the chamber takes forty votes on a busy day, most on single
// articles, and behind the window they would push the day's overall votes out
// of it.
//
// Every Gesamtabstimmung's row is headed "Gesamtabstimmung - Vote sur
// l'ensemble". A Schlussabstimmung's row has no such heading; it opens with the
// bill's title in bold, as the rows of the 50 final votes of 2026 all do. So
// does a row on a motion now and then, which the protocol then turns away: of
// the 626 votes of 2026, the filter kept 192, 150 of them overall or final.
//
// Votes on motions, postulates and initiatives are selected by business
// number, by the convention filedNumberBands describes for the Nationalrat;
// the protocol and the business's type then decide (see filedKind).
const srCandidateFilter = "Language eq 'DE' and Type eq 2 and MeetingCouncilAbbreviation eq 'S' and VoteId ne null and " +
	"(substringof('Gesamtabstimmung',Text) or startswith(Text,'<pd_text><p><b>') or " + srFiledNumberBands + ")"

// srFiledNumberBands is filedNumberBands on the Bulletin's column.
const srFiledNumberBands = "(VoteBusinessNumber mod 10000) ge 300 and (VoteBusinessNumber mod 10000) lt 1000" +
	" or (VoteBusinessNumber mod 10000) ge 3000 and (VoteBusinessNumber mod 10000) lt 5000"

// FetchRecent returns up to limit of the most recent Ständerat votes that may
// be overall or final votes, newest first. Which of them are is settled in
// GroupByAffair, from each vote's protocol.
//
// The Bulletin is read in German whatever the post's language: its rows are
// the same text in every language's feed, and only the German one dates them.
// Titles are fetched in the post's language later.
func (s *Staenderat) FetchRecent(limit int) ([]votes.Vote, error) {
	if limit <= 0 {
		return nil, nil
	}
	var rows []transcriptDTO
	if err := s.c.get("/Transcript", query{
		"$filter":  srCandidateFilter,
		"$orderby": "ID desc",
		"$top":     strconv.Itoa(limit),
		"$select":  "ID,VoteId,IdSession,MeetingDate,VoteBusinessNumber,VoteBusinessShortNumber,VoteBusinessTitle",
	}, &rows); err != nil {
		return nil, err
	}

	out := make([]votes.Vote, 0, len(rows))
	seen := map[string]bool{}
	for _, r := range rows {
		voteID, err := strconv.ParseInt(strings.TrimSpace(r.VoteID), 10, 64)
		if err != nil || voteID <= 0 {
			continue
		}
		session, err := strconv.ParseInt(strings.TrimSpace(r.IdSession), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parlamentch: Bulletin row %s: session %q", r.ID, r.IdSession)
		}
		lp, err := s.legislature(session)
		if err != nil {
			return nil, err
		}
		v := s.toVote(r, lp, voteID)
		// A guard, not a known case: none of the 1,185 Ständerat vote rows
		// since June 2025 names a VoteId twice. A second row would post the
		// vote twice in one run, before the log could record it.
		if seen[v.SourceID] {
			continue
		}
		seen[v.SourceID] = true
		s.candidates[v.SourceID] = srCandidate{legislature: lp, voteID: voteID}
		out = append(out, v)
	}
	return out, nil
}

// SRSourceID is a Ständerat vote's dedup key. The VoteId alone is not enough:
// it restarts with each legislature, and 8618 was a vote in 2013 as well as
// the LSVA's final vote in 2026.
func SRSourceID(legislativePeriod, voteID int64) string {
	return fmt.Sprintf("sr-%d-%d", legislativePeriod, voteID)
}

// toVote maps a Bulletin row. The date is the sitting day; the time, the
// tally and everything else come from the protocol, in GroupByAffair.
func (s *Staenderat) toVote(r transcriptDTO, lp, voteID int64) votes.Vote {
	c := s.c
	affairURL := BusinessURL(c.language(), r.VoteBusinessNumber)
	title := strings.Join(strings.Fields(r.VoteBusinessTitle), " ")
	date, _ := time.ParseInLocation("20060102", r.MeetingDate, zurich)
	number := strconv.FormatInt(voteID, 10)
	return votes.Vote{
		SourceID:     SRSourceID(lp, voteID),
		Jurisdiction: c.jurisdiction.Key,
		Body:         c.jurisdiction.ShortName,
		Language:     c.jurisdiction.Language,
		SessionID:    strings.TrimSpace(r.IdSession),
		Sequence:     number,
		Number:       number,
		Date:         date,
		Title:        title,
		Type:         "Normal",
		SourceURL:    affairURL,
		GroupURL:     affairURL,
		ArchiveURL:   srProtocolURL(s.protocolBase, lp, voteID),
		Attribution:  AttributionFor(c.language()),
		Affair: votes.Affair{
			Number: strings.TrimSpace(r.VoteBusinessShortNumber),
			Title:  title,
			ID:     strconv.FormatInt(r.VoteBusinessNumber, 10),
			URL:    affairURL,
		},
	}
}

// sessionDTO is the part of a Session the protocol path needs.
type sessionDTO struct {
	LegislativePeriodNumber int64 `json:"LegislativePeriodNumber"`
}

// legislature is a session's legislative period.
func (s *Staenderat) legislature(session int64) (int64, error) {
	return s.c.legislatureOf(session)
}

// GroupByAffair reads each vote's protocol, keeps the overall and final
// votes, and groups them by business and sitting day. The business is the
// protocol's, not the Bulletin's (see takeBusiness).
//
// A protocol not yet online is skipped for this run, and the vote is asked for
// again on the next: it is published within a minute of the vote, so this is
// a vote taken in the last minutes before the run. A protocol that cannot be
// read, or does not add up, refuses its vote loudly, as the Nationalrat does a
// partial member list: Type is cleared, and the run fails with a link to it.
func (s *Staenderat) GroupByAffair(vs []votes.Vote) ([][]votes.Vote, error) {
	if len(vs) == 0 {
		return nil, nil
	}
	kept := vs[:0:0]
	for i := range vs {
		v := vs[i]
		cand, ok := s.candidates[v.SourceID]
		if !ok {
			return nil, fmt.Errorf("parlamentch: vote %s was not fetched by this source", v.SourceID)
		}
		res, online, err := s.protocol(v.SourceID, v.ArchiveURL)
		if err != nil {
			return nil, err
		}
		if !online {
			log.Printf("ℹ️  parlamentch: the protocol of Ständerat vote %s is not online yet: %s", v.SourceID, v.ArchiveURL)
			continue
		}
		p := res.p
		if res.err != nil {
			log.Printf("⚠️  parlamentch: Ständerat vote %s: %v (%s)", v.SourceID, res.err, v.ArchiveURL)
			v.Type = ""
			kept = append(kept, v)
			continue
		}
		if p.Ref != cand.voteID {
			log.Printf("⚠️  parlamentch: Ständerat vote %s: protocol is headed Ref. %d (%s)", v.SourceID, p.Ref, v.ArchiveURL)
			v.Type = ""
			kept = append(kept, v)
			continue
		}
		if err := s.takeBusiness(&v, p); err != nil {
			return nil, err
		}
		if kind := srVoteKind(p.Subject); kind != "" {
			if err := s.apply(&v, p, kind); err != nil {
				return nil, err
			}
			kept = append(kept, v)
			continue
		}
		filed, err := s.filedKind(v, p)
		if err != nil {
			return nil, err
		}
		if filed == "" {
			continue
		}
		if err := s.applyFiled(&v, p, filed); err != nil {
			return nil, err
		}
		kept = append(kept, v)
	}
	if len(kept) == 0 {
		return nil, nil
	}
	return votes.GroupByAffairAndDate(kept), nil
}

// takeBusiness puts v on the business its protocol names, where the Bulletin
// names another. In a joint debate the Bulletin lists every vote under the
// first business debated: on 10.12.2026 it has votes 8763 to 8765 on 25.3246,
// while 8764 decided 25.4154 and 8765 adopted 26.4070. The protocol is the
// vote's record.
//
// The Bulletin's title is the other business's, so it is dropped here, and
// applyTally refuses the vote if the right one cannot be fetched.
func (s *Staenderat) takeBusiness(v *votes.Vote, p *srProtocol) error {
	if p.Business == v.Affair.Number {
		return nil
	}
	id, err := businessID(p.Business)
	if err != nil {
		return fmt.Errorf("parlamentch: Ständerat vote %s: %w", v.SourceID, err)
	}
	log.Printf("ℹ️  parlamentch: Ständerat vote %s is on %s by its protocol, on %s by the Bulletin", v.SourceID, p.Business, v.Affair.Number)
	u := BusinessURL(s.c.language(), id)
	v.Title, v.SourceURL, v.GroupURL = "", u, u
	v.Affair = votes.Affair{Number: p.Business, ID: strconv.FormatInt(id, 10), URL: u}
	return nil
}

// businessID is the service's number for a business's short number: 20253246
// for "25.3246", 20250058 for "25.058". Two-digit years from 90 on are the
// 1990s.
func businessID(short string) (int64, error) {
	yy, n, ok := strings.Cut(short, ".")
	year, err := strconv.ParseInt(yy, 10, 64)
	if !ok || err != nil {
		return 0, fmt.Errorf("business number %q", short)
	}
	seq, err := strconv.ParseInt(n, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("business number %q", short)
	}
	if year += 2000; year >= 2090 {
		year -= 100
	}
	return year*10000 + seq, nil
}

// protocols holds every protocol read in this process, by URL, parsed or
// refused. A run builds a source per platform, and without it would download
// each protocol, some 600 kB, once for each; a protocol does not change once
// online. A protocol not yet online is not held, so the next platform asks
// again.
var protocols sync.Map // URL → protocolResult

type protocolResult struct {
	p   *srProtocol
	err error
}

// protocol reads vote's protocol at u. online is false while it is not
// published; err is a download failure, which fails the run. Otherwise the
// result holds the protocol, or why it was refused.
//
// Each answer is a latency line (#201): "pending" while the Bulletin names the
// vote and its protocol is not online, "online" with the vote's time when it
// is first read in a run.
func (s *Staenderat) protocol(vote, u string) (res protocolResult, online bool, err error) {
	if r, ok := protocols.Load(u); ok {
		return r.(protocolResult), true, nil
	}
	data, status, err := s.c.download(u)
	if status == 404 {
		latency.Log("protocol", "body", s.c.Jurisdiction().Key, "vote", vote, "state", "pending")
		return protocolResult{}, false, nil
	}
	if err != nil {
		return protocolResult{}, true, err
	}
	p, perr := parseSRProtocol(data)
	res = protocolResult{p: p, err: perr}
	protocols.Store(u, res)
	var voted time.Time
	if p != nil {
		voted = p.Time
	}
	latency.Log("protocol", "body", s.c.Jurisdiction().Key, "vote", vote, "state", "online", "voted", voted)
	return res, true, nil
}

// reSRVoteKind is an overall or final vote's Gegenstand, in German or, since
// it is typed by hand in either language (see reSRFiledSubject), in French.
var reSRVoteKind = regexp.MustCompile(`(?i)^(?:(gesamtabstimmung|vote sur l['’]ensemble)|schlussabstimmung|vote final)(?:\s|$)`)

// srVoteKind is "Gesamtabstimmung" or "Schlussabstimmung" for a protocol of
// that kind, and "" for every other vote. The Gegenstand names the bill after
// the kind on a business of several ("Gesamtabstimmung Bundesbeschluss 2");
// only the kind is read off it.
func srVoteKind(subject string) string {
	m := reSRVoteKind.FindStringSubmatch(strings.TrimSpace(subject))
	switch {
	case m == nil:
		return ""
	case m[1] != "":
		return "Gesamtabstimmung"
	}
	return "Schlussabstimmung"
}

// apply sets what the protocol of an overall or final vote says on its vote.
func (s *Staenderat) apply(v *votes.Vote, p *srProtocol, kind string) error {
	c := s.c
	id, err := s.applyTally(v, p)
	if err != nil {
		return err
	}
	v.Affair.VoteCount = s.voteCount(id)

	sub := subjectLabel(c.language(), kind)
	if p.Bill > 0 && s.hasSeveralBills(id) {
		sub += ": " + s.billName(id, p.Bill)
	}
	// The meaning is published as the protocol prints it, in German, and
	// only where it is not the plain one: every overall and final vote of
	// 2026 put "Annahme …" to Ja and "Ablehnung" to Nein.
	if !srPlainMeaning(p.MeaningYes, p.MeaningNo) && p.MeaningYes != "" {
		sub += " (" + yesLabels[c.language()] + ": " + p.MeaningYes + ")"
	}
	v.Subtitle = sub
	v.Outcome = billOutcome(p.MeaningYes, p.MeaningNo, v.Decision)
	// What the status card reads off the protocol (see Process).
	c.labels[v.SourceID] = voteLabel{subject: kind, billNumber: p.Bill, meaningYes: p.MeaningYes, meaningNo: p.MeaningNo}
	return nil
}

// Process implements votes.ProcessSource: the path of the bill a Gesamt- or
// Schlussabstimmung was on, as billPath draws it for either chamber, or of
// the motion or postulate a vote decided, as filedPath draws it. It covers a
// Bundesrat's bill at either vote and an initiative's at its
// Schlussabstimmung, as for the Nationalrat; a vote whose Ja did not adopt the
// bill, a tie, an initiative's vote on leave and every other vote get none.
func (s *Staenderat) Process(group []votes.Vote) (*votes.Process, error) {
	c := s.c
	if len(group) != 1 {
		return nil, none(fmt.Sprintf("%d Abstimmungen am selben Tag: nur eine Schluss- oder Gesamtabstimmung allein hat eine Regel", len(group)))
	}
	v := group[0]
	if kind := c.businessKind(v); c.filedKind(v) != "" && c.labels[v.SourceID].subject == "" {
		id, err := strconv.ParseInt(v.Affair.ID, 10, 64)
		if err != nil {
			return nil, none("Geschäftsnummer nicht lesbar")
		}
		var p *votes.Process
		if kind == typeMotion || kind == typePostulat {
			p, err = c.filedVoteProcess(id, councilStates, kind, group)
		} else {
			p, err = s.initiativeProcess(id, kind, v)
		}
		if p != nil {
			p.About = typeAbout[c.language()][kind]
		}
		return p, err
	}
	l := c.labels[v.SourceID]
	final := l.subject == "Schlussabstimmung"
	if !final && l.subject != "Gesamtabstimmung" {
		return nil, none("weder Schluss- noch Gesamtabstimmung")
	}
	id, err := strconv.ParseInt(v.Affair.ID, 10, 64)
	if err != nil {
		return nil, none("Geschäftsnummer nicht lesbar")
	}
	kind := c.businessKind(v)
	switch kind {
	case typeFederalCouncil, typeParlIv, typeStandesIv:
	default:
		return nil, none("Geschäftsart " + kind + ": keine Regel für den Ständerat")
	}
	if !srPlainMeaning(l.meaningYes, l.meaningNo) {
		return nil, none("Ja bedeutet nicht die Annahme des Entwurfs (" + l.meaningYes + ")")
	}
	if v.Decision != outcomeAdopted && v.Decision != outcomeFailed {
		return nil, none("kein Ausgang (Stimmengleichheit)")
	}
	bill := l.billNumber
	if bill == 0 {
		if bill, err = c.soleNumberedBill(id); err != nil {
			return nil, err
		}
		if bill == 0 {
			return nil, none("mehrere Entwürfe, und das Protokoll nennt keinen")
		}
	}
	p, err := c.billPath(id, pathVote{
		council: councilStates, final: final, adopted: v.Decision == outcomeAdopted, at: v.Date,
		yes: deint(v.Yes), no: deint(v.No), billNumber: bill, fromFederalCouncil: kind == typeFederalCouncil,
		ownRules: kind == typeParlIv || kind == typeStandesIv,
	})
	if errors.Is(err, errSeveralBills) {
		return nil, none("mehrere Entwürfe, und das Protokoll nennt keinen")
	}
	if p != nil {
		p.About = typeAbout[c.language()][kind]
		if n := c.billCounts[id]; n > 1 {
			p.Bill = fmt.Sprintf(c.processWords().bill, bill, n)
		}
	}
	return p, err
}

// BillProcesses is each vote's own card where the Ständerat voted on several
// bills of one business in a day: one Gesamtabstimmung or Schlussabstimmung
// per bill, each drawn as Process draws a lone one. Process answers such a
// group with NoProcess; the Nationalrat's BillProcesses does the same for its
// groups that share no process.
func (s *Staenderat) BillProcesses(group []votes.Vote) ([]*votes.Process, error) {
	seen := map[int64]bool{}
	for _, v := range group {
		l := s.c.labels[v.SourceID]
		if l.subject != "Gesamtabstimmung" && l.subject != "Schlussabstimmung" {
			return nil, none("nicht jede Abstimmung eine Schluss- oder Gesamtabstimmung: kein Prozess je Entwurf")
		}
		if l.billNumber > 0 && seen[l.billNumber] {
			return nil, none("zwei Abstimmungen über denselben Entwurf: kein Prozess je Entwurf")
		}
		seen[l.billNumber] = true
	}
	out := make([]*votes.Process, len(group))
	for i, v := range group {
		if s.c.labels[v.SourceID].billNumber <= 0 {
			continue
		}
		p, err := s.Process([]votes.Vote{v})
		var no votes.NoProcess
		if errors.As(err, &no) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i] = p
	}
	return out, nil
}

// applyTally sets what every posted protocol says the same way: the time, the
// tally, the members, and the business's title, type and authors. It returns
// the business's number.
func (s *Staenderat) applyTally(v *votes.Vote, p *srProtocol) (int64, error) {
	c := s.c
	v.Date = p.Time

	ja, nein, enth := p.Totals["+"], p.Totals["-"], p.Totals["="]
	abw := p.Totals["E"] + p.Totals["0"]
	v.Yes, v.No, v.Abstention, v.Absent = &ja, &nein, &enth, &abw
	v.Decision = decisionFor(ja, nein)

	members, err := s.memberVotes(p)
	if err != nil {
		return 0, err
	}
	v.MemberVotes = members

	id, _ := strconv.ParseInt(v.Affair.ID, 10, 64)
	if t := s.title(id); t != "" {
		v.Title, v.Affair.Title = t, t
	} else if v.Title == "" {
		return 0, fmt.Errorf("parlamentch: Ständerat vote %s: no title for business %s, which the Bulletin does not name", v.SourceID, v.Affair.Number)
	}
	v.Affair.Type = c.businessType(id)
	a := c.authorshipOf(id)
	v.Affair.Authors, v.Affair.Fraktion = a.authors, a.fraktion
	v.Affair.Committee, v.Affair.Canton = a.committee, a.canton
	return id, nil
}

// srPlainMeaning reports whether Ja adopted the bill and Nein rejected it,
// the meaning a reader assumes.
func srPlainMeaning(yes, no string) bool {
	yes, no = strings.ToLower(strings.TrimSpace(yes)), strings.ToLower(strings.TrimSpace(no))
	return (yes == "annahme" || strings.HasPrefix(yes, "annahme des ") || strings.HasPrefix(yes, "annahme der ")) &&
		(no == "ablehnung" || strings.HasPrefix(no, "ablehnung des ") || strings.HasPrefix(no, "ablehnung der "))
}

// memberVotes names each protocol line's member, with their Fraktion from the
// roster. The President's line is left out, as the Nationalrat's tally leaves
// out the chair: they did not vote, and are not absent.
//
// A line the roster cannot name costs the post its Fraktion table, not the
// post: the tally is the protocol's own and stands without it. It is logged,
// since it means the roster has fallen behind the chamber.
func (s *Staenderat) memberVotes(p *srProtocol) ([]votes.MemberVote, error) {
	roster, err := s.rosterAt(p.Time)
	if err != nil {
		log.Printf("⚠️  parlamentch: no Ständerat roster for vote %d, posting it without the Fraktion table: %v", p.Ref, err)
		return nil, nil
	}
	out := make([]votes.MemberVote, 0, len(p.Rows))
	for _, r := range p.Rows {
		choice := srChoice(r.Mark)
		if choice == "" {
			continue
		}
		m, ok := roster[srKey(r.LastName, r.FirstName, r.Canton)]
		if !ok {
			log.Printf("⚠️  parlamentch: Ständerat vote %d: %s %s (%s) is not on the roster, posting it without the Fraktion table", p.Ref, r.FirstName, r.LastName, r.Canton)
			return nil, nil
		}
		out = append(out, votes.MemberVote{
			Name:     strings.TrimSpace(r.FirstName + " " + r.LastName),
			Fraktion: s.c.fraktionLabel(m.ParlGroupAbbreviation, ""),
			Choice:   choice,
		})
	}
	return out, nil
}

// srChoice maps a protocol mark onto the formatters' vocabulary, or "" for the
// President's.
func srChoice(mark string) string {
	switch mark {
	case "+":
		return "Ja"
	case "-":
		return "Nein"
	case "=":
		return "Enthaltung"
	case "E", "0":
		return "Abwesend"
	}
	return ""
}

// srSeat is one row of MemberCouncil, as the Ständerat roster reads it.
type srSeat struct {
	FirstName             string `json:"FirstName"`
	LastName              string `json:"LastName"`
	CantonAbbreviation    string `json:"CantonAbbreviation"`
	ParlGroupAbbreviation string `json:"ParlGroupAbbreviation"`
	DateLeaving           string `json:"DateLeaving"`
}

func srKey(last, first, canton string) string {
	return strings.ToLower(strings.TrimSpace(last) + "|" + strings.TrimSpace(first) + "|" + strings.TrimSpace(canton))
}

// rosterWindow is how far back the roster reaches for members who have left:
// far enough for any vote still in the fetch window.
const rosterWindow = 90 * 24 * time.Hour

// rosterAt is the members who sat on the day of a vote, by srKey.
//
// It reads MemberCouncil, one row per person with their present Fraktion,
// rather than MemberCouncilHistory: the history repeats a row under one ID
// with each Fraktion a member ever belonged to, undated, and dates Daniel
// Jositsch's mandate from after votes he took. Who has left is read off
// DateLeaving, inclusive of the day, since a member and their successor can
// both appear on that day and are told apart by name anyway.
func (s *Staenderat) rosterAt(t time.Time) (map[string]srSeat, error) {
	if s.roster == nil {
		since := time.Now().Add(-rosterWindow).UTC().Format("2006-01-02T15:04:05")
		var rows []srSeat
		if err := s.c.get("/MemberCouncil", query{
			"$filter": fmt.Sprintf("Language eq '%s' and Council eq %d and (DateLeaving eq null or DateLeaving ge datetime'%s')", s.c.odataLanguage(), CouncilStaenderat, since),
			"$select": "FirstName,LastName,CantonAbbreviation,ParlGroupAbbreviation,DateLeaving",
		}, &rows); err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("parlamentch: the Ständerat roster is empty")
		}
		s.roster = rows
	}
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zurich)
	out := make(map[string]srSeat, len(s.roster))
	for _, m := range s.roster {
		if left := parseODataDate(m.DateLeaving); !left.IsZero() && left.Before(day) {
			continue
		}
		out[srKey(m.LastName, m.FirstName, m.CantonAbbreviation)] = m
	}
	return out, nil
}

// title is a business's title in the post's language, or "" when it cannot
// be fetched: the Bulletin's is German in every feed.
func (s *Staenderat) title(id int64) string {
	if t, ok := s.titles[id]; ok {
		return t
	}
	var b struct {
		Title string `json:"Title"`
	}
	if err := s.c.getOne(fmt.Sprintf("/Business(ID=%d,Language='%s')", id, s.c.odataLanguage()), query{
		"$select": "Title",
	}, &b); err != nil {
		log.Printf("⚠️  parlamentch: could not fetch the title of business %d: %v", id, err)
		return ""
	}
	t := strings.Join(strings.Fields(b.Title), " ")
	s.titles[id] = t
	return t
}

// hasSeveralBills reports whether a business holds more than one numbered
// bill. When the service cannot say it answers true, for the reason the
// Nationalrat's does: a bill named needlessly costs a longer label, one left
// out leaves two cards nothing tells apart.
func (s *Staenderat) hasSeveralBills(id int64) bool {
	if several, ok := s.several[id]; ok {
		return several
	}
	n, err := s.c.count("/Bill", fmt.Sprintf("Language eq 'DE' and BusinessNumber eq %d and BillNumber gt 1", id))
	if err != nil {
		log.Printf("⚠️  parlamentch: could not count the bills of business %d, naming the bill: %v", id, err)
		return true
	}
	s.several[id] = n > 0
	return n > 0
}

// billName names one bill of a business in the post's language. The Bill set
// titles every bill with the business's title, so the name is the
// Nationalrat's: its vote rows title each bill, and in the usual case the
// Nationalrat has voted on it first. Where it has not, the bill is named by
// its number.
func (s *Staenderat) billName(id, bill int64) string {
	var rows []struct {
		BillTitle *string `json:"BillTitle"`
	}
	err := s.c.get("/Vote", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d and BillNumber eq %d and BillTitle ne null", s.c.odataLanguage(), id, bill),
		"$top":    "1",
		"$select": "BillTitle",
	}, &rows)
	if err == nil && len(rows) > 0 {
		if t := strings.TrimSpace(deref(rows[0].BillTitle)); t != "" {
			return t
		}
	}
	if err != nil {
		log.Printf("⚠️  parlamentch: could not fetch the title of bill %d of business %d: %v", bill, id, err)
	}
	return fmt.Sprintf(billNumberLabels[s.c.language()], bill)
}

// billNumberLabels name a bill by its number where no title is to be had.
var billNumberLabels = map[votes.Language]string{
	votes.German:  "Entwurf %d",
	votes.French:  "projet %d",
	votes.Italian: "disegno %d",
}

// voteCount is how many votes the Ständerat has taken on a business, counted
// from the Bulletin, or 0 when the service cannot say. It counts rows, which
// is counting votes: each vote row names one VoteId, and no VoteId has been
// found on two rows (see FetchRecent).
func (s *Staenderat) voteCount(id int64) int {
	if n, ok := s.counts[id]; ok {
		return n
	}
	n, err := s.c.count("/Transcript", fmt.Sprintf("Language eq 'DE' and Type eq 2 and MeetingCouncilAbbreviation eq 'S' and VoteId ne null and VoteBusinessNumber eq %d", id))
	if err != nil {
		log.Printf("⚠️  parlamentch: could not count the Ständerat's votes on business %d: %v", id, err)
		n = 0
	}
	s.counts[id] = n
	return n
}

// initiativeProcess is the card of the Ständerat's vote on an initiative's
// leave, as initiativePath draws it: a vote whose outcome the protocol's
// meanings settle.
func (s *Staenderat) initiativeProcess(id int64, kind string, v votes.Vote) (*votes.Process, error) {
	if v.Outcome != outcomeLeave && v.Outcome != outcomeNoLeave {
		return nil, none("Ausgang nicht lesbar: keine Regel")
	}
	return s.c.initiativePath(id, initiativeVote{council: councilStates, kind: kind, leave: v.Outcome == outcomeLeave, v: v})
}
