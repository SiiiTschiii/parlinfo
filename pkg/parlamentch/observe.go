package parlamentch

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Observed is one entry the service holds for a business: a status or a
// chamber's resolution on one of its bills, with the time the service gives it.
//
// A resolution's code and text are a decision, not a row: on one day both
// chambers can record "Beschluss gemäss Antrag der Einigungskonferenz" on the
// same bill. Council and Bill tell the two apart.
type Observed struct {
	Kind    string // "status" or "resolution"
	Code    int    // BusinessStatusId or ResolutionId
	Name    string // BusinessStatusName or ResolutionText
	At      time.Time
	Council string // a resolution's chamber, as the service names it
	Bill    int64  // a resolution's bill number; 0 for the business's only bill

	// Modified is when the service last saved a status's row. At can be
	// earlier than the status's entry: one entered the morning after a vote is
	// often dated on the vote's day, at the clock time of its entry (19.3766:
	// dated 10.12.2026 08:53, saved 11.12.2026 08:54). A later save of the
	// business overwrites Modified, so it is an upper bound, and the entry
	// itself only until then.
	Modified time.Time
}

// Observe is what the service holds for business id from since's day on: its
// statuses, and the resolutions on its bills. Both are kept by day: a status's
// clock time is its entry's, which can be a day later (see Observed.Modified). It is read for #201, to learn
// how long after a vote its next step is published; the bot does not post
// from it.
func (c *Client) Observe(id int64, since time.Time) ([]Observed, error) {
	var out []Observed
	sinceDay := since.In(zurich).Format("2006-01-02")
	var ss []businessStatusDTO
	if err := c.get("/BusinessStatus", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "BusinessStatusId,BusinessStatusName,BusinessStatusDate,Modified",
	}, &ss); err != nil {
		return nil, err
	}
	for _, s := range ss {
		if t := parseODataDate(s.BusinessStatusDate); t.Format("2006-01-02") >= sinceDay {
			out = append(out, Observed{Kind: "status", Code: s.BusinessStatusID, Name: s.BusinessStatusName, At: t, Modified: parseODataDate(s.Modified)})
		}
	}
	var bills []billDTO
	if err := c.get("/Bill", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "ID,BillNumber,BillType",
	}, &bills); err != nil {
		return nil, err
	}
	for _, b := range bills {
		rs, err := c.resolutions(b)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			// A resolution's date is a day (see odataDay), written as
			// midnight of that day in Zürich.
			day := odataDay(r.ResolutionDate)
			if day == "" || day < sinceDay {
				continue
			}
			t, _ := time.ParseInLocation("2006-01-02", day, zurich)
			out = append(out, Observed{Kind: "resolution", Code: r.ResolutionID, Name: r.ResolutionText, At: t, Council: r.CouncilName, Bill: b.BillNumber})
		}
	}
	return out, nil
}

// LogRecentBusiness writes a latency line for every status and resolution of
// each business that src's latest votes, of the last window, were on — and
// one line saying none is recorded for a business with none, so that the
// first run that sees its next step stands out. client reads the businesses
// in the source's language.
//
// Votes are kept and written by their day, not their time: the Ständerat's
// Bulletin gives only the sitting's day, and its exact time is in the
// protocol, which this read-only probe does not download. The posted and
// protocol lines carry the exact time.
func LogRecentBusiness(src votes.Source, client *Client, limit int, window time.Duration) error {
	vs, err := src.FetchRecent(limit)
	if err != nil {
		return err
	}
	since := latency.Now().Add(-window)
	sinceDay := since.In(zurich).Format("2006-01-02")
	body := src.Jurisdiction().Key
	lastVote := map[int64]votes.Vote{}
	for _, v := range vs {
		id, err := strconv.ParseInt(v.Affair.ID, 10, 64)
		if err != nil || v.Date.In(zurich).Format("2006-01-02") < sinceDay {
			continue
		}
		if w, ok := lastVote[id]; !ok || v.Date.After(w.Date) {
			lastVote[id] = v
		}
	}
	for id, v := range lastVote {
		obs, err := client.Observe(id, since)
		if err != nil {
			return fmt.Errorf("business %d: %w", id, err)
		}
		day := v.Date.In(zurich).Format("2006-01-02")
		if len(obs) == 0 {
			latency.Log("business", "body", body, "business", v.Affair.Number, "last_vote", v.SourceID, "vote_day", day, "kind", "none")
		}
		for _, o := range obs {
			kv := []any{"body", body, "business", v.Affair.Number, "last_vote", v.SourceID, "vote_day", day,
				"kind", o.Kind, "code", o.Code, "name", o.Name, "at", o.At}
			switch o.Kind {
			case "status":
				kv = append(kv, "modified", o.Modified)
			case "resolution":
				kv = append(kv, "council", o.Council, "bill", o.Bill)
			}
			latency.Log("business", kv...)
		}
	}
	return nil
}

// Client is the Ständerat's client, for LogRecentBusiness.
func (s *Staenderat) Client() *Client { return s.c }

// LogRecentRules draws the card of each business src's latest votes, of the
// last window, were on, so that withRecorded compares its rule with the
// status recorded since and logs where they differ (event=rule). The bot
// draws a card when it posts, which can be before the status is in; this
// draws it again once it may be. Nothing is posted.
func LogRecentRules(src votes.Source, limit int, window time.Duration) error {
	ps, ok := src.(votes.ProcessSource)
	if !ok {
		return nil
	}
	vs, err := src.FetchRecent(limit)
	if err != nil {
		return err
	}
	sinceDay := latency.Now().Add(-window).In(zurich).Format("2006-01-02")
	var recent []votes.Vote
	for _, v := range vs {
		if v.Date.In(zurich).Format("2006-01-02") >= sinceDay {
			recent = append(recent, v)
		}
	}
	groups, err := src.GroupByAffair(recent)
	if err != nil {
		return err
	}
	// As the bot posts: the group's card, or each bill's where they share
	// none (voteposting's attachProcesses). A business without a card has
	// nothing to compare; one that could not be drawn makes the probe
	// incomplete, after the others are drawn.
	bs, perBill := src.(votes.BillProcessSource)
	var errs []error
	for _, g := range groups {
		_, err := ps.Process(g)
		var none votes.NoProcess
		if errors.As(err, &none) && perBill {
			_, err = bs.BillProcesses(g)
		}
		// A conflict is what this is here to log, and withRecorded has.
		var conflict votes.ProcessConflict
		if err != nil && !errors.As(err, &none) && !errors.As(err, &conflict) {
			errs = append(errs, fmt.Errorf("%s %s: %w", g[0].Affair.Number, g[0].DateString(), err))
		}
	}
	return errors.Join(errs...)
}
