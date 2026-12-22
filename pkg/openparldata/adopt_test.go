package openparldata

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const budgetTitle = "Festsetzung Budget für das Rechnungsjahr 2027"

// budgetVoting is a voting as the listing serves it; affair 0 is none.
func budgetVoting(id, affair int, day, title string) map[string]any {
	v := map[string]any{
		"id":              id,
		"external_id":     fmt.Sprintf("ext-%d", id),
		"date":            fmt.Sprintf("%sT10:%02d:00", day, id),
		"title_de":        title,
		"results_yes":     88,
		"results_no":      89,
		"url_external_de": fmt.Sprintf("https://example.ch/vote/%d", id),
	}
	if affair != 0 {
		v["affair_id"] = affair
		v["affair_title_de"] = title + " und KEF"
	}
	return v
}

// adoptClient serves the listing, and an affair only for a voting that has one,
// which is what the API does.
func adoptClient(t *testing.T, listing ...map[string]any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id int
		switch {
		case r.URL.Path == "/votings/":
			data := []map[string]any{}
			for _, v := range listing {
				if want := r.URL.Query().Get("affair_id"); want == "" || want == fmt.Sprint(v["affair_id"]) {
					data = append(data, v)
				}
			}
			writeJSON(w, map[string]any{"data": data})
		case strings.HasSuffix(r.URL.Path, "/affairs"):
			_, _ = fmt.Sscanf(r.URL.Path, "/votings/%d/affairs", &id)
			for _, v := range listing {
				if v["id"] == id && v["affair_id"] != nil {
					writeJSON(w, map[string]any{"data": []map[string]any{{
						"id": v["affair_id"], "number": fmt.Sprintf("nr-%v", v["affair_id"]),
						"type_name_de": "Vorlage", "url_external_de": "https://example.ch/geschaeft",
					}}})
					return
				}
			}
			writeJSON(w, []any{})
		default:
			writeJSON(w, map[string]any{"data": []any{}})
		}
	}))
	t.Cleanup(srv.Close)
	c := New(testJurisdiction, "ZH")
	c.SetBaseURL(srv.URL)
	c.retryDelay = 0
	return c
}

// On 14.12.2026 17 budget votes arrived without their affair and were posted
// one by one. The linked votes were out already, so only the listing still
// knew the affair: grouping sees the unlinked ones alone.
func TestVotesWithoutTheirAffairJoinTheBusinessOfTheSameTitle(t *testing.T) {
	const day = "2026-12-14"
	c := adoptClient(t,
		budgetVoting(1, 7, day, budgetTitle),
		budgetVoting(2, 0, day, budgetTitle),
		budgetVoting(3, 0, day, budgetTitle),
	)
	vs, err := c.FetchRecent(10)
	if err != nil {
		t.Fatal(err)
	}
	c.WithDetails(&stubDetails{byVoting: map[string]VoteDetail{
		"ext-2": {Type: "Normal", Subject: "Antrag 47/47a"},
		"ext-3": {Type: "Normal"},
	}})

	groups, err := c.GroupByAffair(vs[1:])
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0]) != 3 {
		t.Fatalf("got %d groups, want the three votes in one", len(groups))
	}
	for _, v := range groups[0][1:] {
		if v.Affair.Number != "nr-7" || v.Affair.Type != "Vorlage" || v.SourceURL != "https://example.ch/geschaeft" {
			t.Errorf("%s: affair %+v, link %q; want those of affair 7", v.SourceID, v.Affair, v.SourceURL)
		}
		if v.Title != budgetTitle+" und KEF" {
			t.Errorf("%s: Title = %q, want the affair's", v.SourceID, v.Title)
		}
	}
	if got := groups[0][1].Subtitle; got != "Antrag 47/47a" {
		t.Errorf("Subtitle = %q, want the detail source's subject", got)
	}
	if got := groups[0][2].Subtitle; got != budgetTitle {
		t.Errorf("Subtitle = %q, want the voting title where there is no subject", got)
	}
}

func TestVotesWithoutAnAffairStayApartWithoutOneClearMatch(t *testing.T) {
	const day = "2026-12-14"
	for name, listing := range map[string][]map[string]any{
		"no affair has the title": {
			budgetVoting(1, 7, day, budgetTitle),
			budgetVoting(2, 0, day, "Mitteilungen"), budgetVoting(3, 0, day, "Mitteilungen"),
		},
		"two affairs share the title": {
			budgetVoting(1, 7, day, budgetTitle), budgetVoting(4, 8, day, budgetTitle),
			budgetVoting(2, 0, day, budgetTitle), budgetVoting(3, 0, day, budgetTitle),
		},
		"the affair was voted on another day": {
			budgetVoting(1, 7, "2026-12-07", budgetTitle),
			budgetVoting(2, 0, day, budgetTitle), budgetVoting(3, 0, day, budgetTitle),
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := adoptClient(t, listing...)
			vs, err := c.FetchRecent(10)
			if err != nil {
				t.Fatal(err)
			}
			groups, err := c.GroupByAffair(vs)
			if err != nil {
				t.Fatal(err)
			}
			for _, g := range groups {
				for _, v := range g {
					if (v.SourceID == "ext-2" || v.SourceID == "ext-3") && len(g) != 1 {
						t.Errorf("%s was grouped with %d other votes", v.SourceID, len(g)-1)
					}
				}
			}
		})
	}
}
