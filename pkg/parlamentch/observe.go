package parlamentch

import (
	"fmt"
	"strconv"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Observed is one entry the service holds for a business: a status or a
// chamber's resolution on one of its bills, with the time the service gives it.
type Observed struct {
	Kind string // "status" or "resolution"
	Code int    // BusinessStatusId or ResolutionId
	Name string // BusinessStatusName or ResolutionText
	At   time.Time
}

// Observe is what the service holds for business id since since: its
// statuses, and the resolutions on its bills. It is read for #201, to learn
// how long after a vote its next step is published; the bot does not post
// from it.
func (c *Client) Observe(id int64, since time.Time) ([]Observed, error) {
	var out []Observed
	var ss []businessStatusDTO
	if err := c.get("/BusinessStatus", query{
		"$filter": fmt.Sprintf("Language eq '%s' and BusinessNumber eq %d", c.odataLanguage(), id),
		"$select": "BusinessStatusId,BusinessStatusName,BusinessStatusDate",
	}, &ss); err != nil {
		return nil, err
	}
	for _, s := range ss {
		if t := odataInstant(s.BusinessStatusDate); !t.Before(since) {
			out = append(out, Observed{"status", s.BusinessStatusID, s.BusinessStatusName, t})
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
			if day == "" || day < since.In(zurich).Format("2006-01-02") {
				continue
			}
			t, _ := time.ParseInLocation("2006-01-02", day, zurich)
			out = append(out, Observed{"resolution", r.ResolutionID, r.ResolutionText, t})
		}
	}
	return out, nil
}

// LogRecentBusiness writes a latency line for every status and resolution of
// each business that src's latest votes, of the last window, were on — and
// one line saying none is recorded for a business with none, so that the
// first run that sees its next step stands out. client reads the businesses
// in the source's language.
func LogRecentBusiness(src votes.Source, client *Client, limit int, window time.Duration) error {
	vs, err := src.FetchRecent(limit)
	if err != nil {
		return err
	}
	since := latency.Now().Add(-window)
	body := src.Jurisdiction().Key
	lastVote := map[int64]votes.Vote{}
	for _, v := range vs {
		id, err := strconv.ParseInt(v.Affair.ID, 10, 64)
		if err != nil || v.Date.Before(since) {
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
		if len(obs) == 0 {
			latency.Log("business", "body", body, "business", v.Affair.Number, "last_vote", v.SourceID, "voted", v.Date, "kind", "none")
		}
		for _, o := range obs {
			latency.Log("business", "body", body, "business", v.Affair.Number, "last_vote", v.SourceID, "voted", v.Date,
				"kind", o.Kind, "code", o.Code, "name", o.Name, "at", o.At)
		}
	}
	return nil
}

// Client is the Ständerat's client, for LogRecentBusiness.
func (s *Staenderat) Client() *Client { return s.c }
