package parlamentch

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// repeatServer serves one Ordnungsantrag to repeat a vote, at the given time,
// with the given Ja and Nein counts.
func repeatServer(t *testing.T, at time.Time, ja, nein string) *Client {
	t.Helper()
	// The service writes Swiss wall-clock time as if it were UTC; see
	// parseODataDate.
	wall := time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), 0, time.UTC)
	orders := `{"d":{"results":[{"ID":34372,"Subject":"Ordnungsantrag Matter (Wiederholen der Gesamtabstimmung)","VoteEnd":"/Date(` +
		strconv.FormatInt(wall.UnixMilli(), 10) + `)/"}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		filter := r.URL.Query().Get("$filter")
		switch {
		case r.URL.Path == "/Voting/$count" && strings.Contains(filter, "Decision eq 1"):
			_, _ = rw.Write([]byte(ja))
		case r.URL.Path == "/Voting/$count" && strings.Contains(filter, "Decision eq 2"):
			_, _ = rw.Write([]byte(nein))
		case r.URL.Path == "/Vote" && strings.Contains(filter, "BusinessNumber eq 1 "):
			// Nothing filed on 00.000 that day.
			_, _ = rw.Write([]byte(`{"d":{"results":[]}}`))
		case r.URL.Path == "/Vote":
			_, _ = rw.Write([]byte(orders))
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(votes.Jurisdiction{Key: "nationalrat"})
	c.SetBaseURL(srv.URL)
	c.maxAttempts = 1
	return c
}

// gesamt is a group of Gesamtabstimmungen alike on 25.060, at the given times
// of 08.09.2025.
func gesamt(c *Client, at ...time.Time) []votes.Vote {
	var g []votes.Vote
	for i, t := range at {
		v := votes.Vote{SourceID: string(rune('a' + i)), Date: t, Subtitle: "Gesamtabstimmung", Affair: votes.Affair{ID: "20250060", Number: "25.060"}}
		c.labels[v.SourceID] = voteLabel{subject: "Gesamtabstimmung", billNumber: 1, meaningYes: "Annahme der Vorlage", meaningNo: "Ablehnung der Vorlage"}
		g = append(g, v)
	}
	return g
}

func standingIDs(c *Client, g []votes.Vote) string {
	var ids []string
	for _, v := range c.standing(g) {
		ids = append(ids, v.SourceID)
	}
	return strings.Join(ids, ",")
}

// 25.060 on 08.09.2025: a Gesamtabstimmung, an adopted Ordnungsantrag to
// repeat it (181:0), and the repeated Gesamtabstimmung. The second replaces
// the first, and is labelled as the repetition.
func TestMarkRepeats(t *testing.T) {
	order := swiss(2025, 9, 8, 16, 58)
	c := repeatServer(t, order, "181", "0")
	g := gesamt(c, swiss(2025, 9, 8, 16, 54), swiss(2025, 9, 8, 16, 59))
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	c.label(g)
	if g[0].Subtitle != "Gesamtabstimmung" || g[1].Subtitle != "Gesamtabstimmung (Wiederholung)" {
		t.Errorf("subtitles = %q, %q", g[0].Subtitle, g[1].Subtitle)
	}
	if got := standingIDs(c, g); got != "b" {
		t.Errorf("standing = %s, want the repeated vote alone", got)
	}
}

// An Ordnungsantrag the chamber rejected repeats nothing.
func TestMarkRepeats_RejectedOrder(t *testing.T) {
	c := repeatServer(t, swiss(2025, 9, 8, 16, 58), "60", "120")
	g := gesamt(c, swiss(2025, 9, 8, 16, 54), swiss(2025, 9, 8, 16, 59))
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	if got := standingIDs(c, g); got != "a,b" {
		t.Errorf("standing = %s, want both", got)
	}
}

// Of three votes alike, an order between the second and third replaces the
// second alone: votes pair only with the next one alike.
func TestMarkRepeats_OnlyConsecutive(t *testing.T) {
	c := repeatServer(t, swiss(2025, 9, 8, 17, 5), "181", "0")
	g := gesamt(c, swiss(2025, 9, 8, 16, 54), swiss(2025, 9, 8, 17, 0), swiss(2025, 9, 8, 17, 10))
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	if got := standingIDs(c, g); got != "a,c" {
		t.Errorf("standing = %s, want a,c", got)
	}
}

// Without an Ordnungsantrag between them, two votes alike stay as they are:
// 24.314 voted twice, and nothing says why.
func TestMarkRepeats_NoOrder(t *testing.T) {
	c := repeatServer(t, swiss(2025, 9, 8, 18, 0), "181", "0")
	g := gesamt(c, swiss(2025, 9, 8, 16, 54), swiss(2025, 9, 8, 16, 59))
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	if got := standingIDs(c, g); got != "a,b" {
		t.Errorf("standing = %s, want both", got)
	}
}

// A repetition recorded without a bill pairs with the earlier vote its
// members voted most like, and only where that one stands out: two
// candidates the members voted alike in leave both as they are.
func TestMarkRepeats_UnnamedBill(t *testing.T) {
	members := func(choices string) []votes.MemberVote {
		var m []votes.MemberVote
		for i, ch := range choices {
			choice := "Ja"
			if ch == 'n' {
				choice = "Nein"
			}
			m = append(m, votes.MemberVote{Name: strconv.Itoa(i), Choice: choice})
		}
		return m
	}
	group := func(c *Client, first, second, repeat string) []votes.Vote {
		g := []votes.Vote{
			{SourceID: "a", Date: swiss(2025, 9, 8, 16, 50), MemberVotes: members(first)},
			{SourceID: "b", Date: swiss(2025, 9, 8, 16, 52), MemberVotes: members(second)},
			{SourceID: "c", Date: swiss(2025, 9, 8, 16, 59), MemberVotes: members(repeat)},
		}
		for i := range g {
			g[i].Subtitle, g[i].Affair = "Schlussabstimmung", votes.Affair{ID: "20250060", Number: "25.060"}
			c.labels[g[i].SourceID] = voteLabel{subject: "Vote final", billNumber: int64(i + 1), bill: "Entwurf " + strconv.Itoa(i+1), meaningYes: "Adopter le projet", meaningNo: "Rejeter le projet"}
		}
		l := c.labels["c"]
		l.billNumber, l.bill = 0, ""
		c.labels["c"] = l
		return g
	}

	// The repeat agrees with a on 9 of 10 members, with b on 1.
	c := repeatServer(t, swiss(2025, 9, 8, 16, 58), "181", "0")
	g := group(c, "jjjjjnnnnn", "nnnnnjjjjj", "jjjjjnnnnj")
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	if got := standingIDs(c, g); got != "b,c" {
		t.Errorf("standing = %s, want the repeat to replace a", got)
	}
	if l := c.labels["c"]; l.billNumber != 1 || l.bill != "Entwurf 1" {
		t.Errorf("repeat took bill %d %q, want a's", l.billNumber, l.bill)
	}

	// a and b went alike: the members do not say which was repeated.
	c = repeatServer(t, swiss(2025, 9, 8, 16, 58), "181", "0")
	g = group(c, "jjjjjnnnnn", "jjjjjnnnnn", "jjjjjnnnnj")
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	if got := standingIDs(c, g); got != "a,b,c" {
		t.Errorf("standing = %s, want all three", got)
	}
}

// An Ordnungsantrag on 00.000 names the business it concerns, typed by hand.
func TestNamesBusiness(t *testing.T) {
	for subject, want := range map[string]bool{
		"Motion d'ordre Marti Samira (répéter le vote sur l'objet 25. 059)":        true,
		"Ordnungsantrag Glättli (Wiederholung der Abstimmung zum Geschäft 25.059)": true,
		"Motion d'ordre Nause - répétition du vote sur la motion 25.3326":          false,
		"Ordnungsantrag Glarner (Wiederholen der Abstimmung bei Art. 8f)":          false,
	} {
		if got := namesBusiness(subject, "25.059"); got != want {
			t.Errorf("namesBusiness(%q) = %v, want %v", subject, got, want)
		}
	}
}

// One Ordnungsantrag repeats one vote. Where it already paired a vote alike
// with its repetition, a later vote without a bill is not paired by it with
// another bill's vote, however alike the members voted.
func TestMarkRepeats_OrderRepeatsOneVote(t *testing.T) {
	c := repeatServer(t, swiss(2025, 9, 8, 16, 58), "181", "0")
	members := []votes.MemberVote{{Name: "x", Choice: "Ja"}, {Name: "y", Choice: "Nein"}}
	at := []time.Time{swiss(2025, 9, 8, 16, 50), swiss(2025, 9, 8, 16, 52), swiss(2025, 9, 8, 16, 59), swiss(2025, 9, 8, 17, 1)}
	bills := []int64{1, 2, 2, 0}
	var g []votes.Vote
	for i, id := range []string{"a", "b", "b2", "c"} {
		g = append(g, votes.Vote{SourceID: id, Date: at[i], Subtitle: "Schlussabstimmung", MemberVotes: members,
			Affair: votes.Affair{ID: "20250060", Number: "25.060"}})
		bill := ""
		if bills[i] > 0 {
			bill = "Entwurf " + strconv.FormatInt(bills[i], 10)
		}
		c.labels[id] = voteLabel{subject: "Vote final", billNumber: bills[i], bill: bill, meaningYes: "Adopter le projet", meaningNo: "Rejeter le projet"}
	}
	if err := c.markRepeats(g); err != nil {
		t.Fatal(err)
	}
	if got := standingIDs(c, g); got != "a,b2,c" {
		t.Errorf("standing = %s, want b alone replaced", got)
	}
	if l := c.labels["c"]; l.repeat || l.billNumber != 0 {
		t.Errorf("c paired by an order already used: %+v", l)
	}
}
