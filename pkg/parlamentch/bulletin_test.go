package parlamentch

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// Rows of the Bulletin as the service served them for 26.041 on 03.12.2026,
// trimmed to what the parser reads. The heading row read out BB II and then
// BB III before the vote on BB III; the French repeats each heading below it.
const (
	headingRow = `<pd_text><p><b>3.</b>[NB]<b>Bundesbeschluss II über den Finanzplan für die Jahre 2028-2030</b>[GZ]</p>
<p><b>3.</b>[NB]<b>Arrêté fédéral II concernant le plan financier pour les années 2028-2030</b>[GZ]</p>
<p><b>Art. 1 </b>[GZ]</p>
<p><i>Antrag der Kommission </i>[GZ]</p>
<p><b>4.</b>[NB]<b>Bundesbeschluss III über die Entnahmen aus dem Bahninfrastrukturfonds für das Jahr</b> [PAGE 2210] <b>2027</b>[GZ]</p>
<p><b>4.</b>[NB]<b>Arrêté fédéral III concernant les prélèvements sur le fonds d'infrastructure ferroviaire pour l'année 2027</b>[GZ]</p>
<p><b>Departement für Verteidigung, Bevölkerungsschutz und Sport</b>[GZ]</p></pd_text>`
	voteRow = `<pd_text><p><i>Gesamtabstimmung - Vote sur l'ensemble </i>[GZ]</p>
<p>[NAM][GZ]</p>
<p>Für Annahme des Entwurfes ... 65 Stimmen [GZ]</p>
<p>Dagegen ... 113 Stimmen [GZ]</p>
<p>(7 Enthaltungen)</p></pd_text>`
	unanimousRow = `<pd_text><p><i>Gesamtabstimmung - Vote sur l'ensemble </i>[GZ]</p>
<p>Für Annahme des Entwurfes ... 180 Stimmen [GZ]</p>
<p>(Einstimmigkeit) [GZ]</p></pd_text>`
	proposalRow = `<pd_text><p><i>Abstimmung - Vote </i>[GZ]</p>
<p>Für den Antrag der Mehrheit ... 125 Stimmen[GZ]</p>
<p>Für den Antrag der Minderheit ... 59 Stimmen[GZ]</p></pd_text>`
)

func TestDecreeHeading_TakesTheLastAndItsFrench(t *testing.T) {
	h := decreeHeading(headingRow)
	if got, want := h[votes.German], "Bundesbeschluss III über die Entnahmen aus dem Bahninfrastrukturfonds für das Jahr 2027"; got != want {
		t.Errorf("German = %q, want %q", got, want)
	}
	if got, want := h[votes.French], "Arrêté fédéral III concernant les prélèvements sur le fonds d'infrastructure ferroviaire pour l'année 2027"; got != want {
		t.Errorf("French = %q, want %q", got, want)
	}
	if decreeHeading(voteRow) != nil {
		t.Error("a vote row without a heading was read as naming a decree")
	}
}

func TestResultOf(t *testing.T) {
	tests := []struct {
		name         string
		row          string
		for_, agnst  int
		wantRecorded bool
	}{
		{"for and against", voteRow, 65, 113, true},
		{"unanimous", unanimousRow, 180, 0, true},
		{"a vote between proposals states no result on a bill", proposalRow, 0, 0, false},
	}
	for _, tt := range tests {
		f, a, ok := resultOf(tt.row)
		if ok != tt.wantRecorded || (ok && (f != tt.for_ || a != tt.agnst)) {
			t.Errorf("%s: got %d:%d ok=%v, want %d:%d ok=%v", tt.name, f, a, ok, tt.for_, tt.agnst, tt.wantRecorded)
		}
	}
}

func TestDecreeTitle(t *testing.T) {
	heading := func(de, fr string) map[votes.Language]string {
		return map[votes.Language]string{votes.German: de, votes.French: fr}
	}
	tests := []struct {
		l       votes.Language
		heading map[votes.Language]string
		want    string
	}{
		{votes.German, heading("Bundesbeschluss Ia über den Voranschlag für das Jahr 2027", ""), "Voranschlag 2027"},
		{votes.French, heading("", "Arrêté fédéral Ia concernant le budget pour l'année 2027"), "Budget 2027"},
		{votes.Italian, heading("Bundesbeschluss Ib über die Planungsgrössen im Nachtrag II zum Voranschlag 2026", ""), "Grandezze di pianificazione nell’aggiunta II al preventivo 2026"}, //nolint:misspell // Italian
		// An act named after its subject keeps its name.
		{votes.German, heading("Bundesgesetz über den Rüstungsfonds", ""), "Bundesgesetz über den Rüstungsfonds"},
		// Italian has no Bulletin text, and no table entry for this decree.
		{votes.Italian, heading("Bundesgesetz über den Rüstungsfonds", ""), ""},
	}
	for _, tt := range tests {
		if got := decreeTitle(tt.l, tt.heading); got != tt.want {
			t.Errorf("%s %q: got %q, want %q", tt.l, tt.heading, got, tt.want)
		}
	}
}

func TestIsInverted(t *testing.T) {
	tests := []struct {
		yes, no string
		want    bool
	}{
		{"Antrag der Mehrheit (Ablehnung der Vorlage)", "Antrag der Minderheit Kaufmann (Annahme der Vorlage)", true},
		{"Annahme der Vorlage", "Ablehnung der Vorlage", false},
		// Ja adopted the bill, which recommends rejecting an initiative.
		{"Annahme der Vorlage (Empfehlung auf Ablehnung der Volksinitiative)", "Ablehnung der Vorlage", false},
		{"Proposition de la majorité", "Proposition de la minorité", false},
	}
	for _, tt := range tests {
		if got := isInverted(tt.yes, tt.no); got != tt.want {
			t.Errorf("isInverted(%q, %q) = %v, want %v", tt.yes, tt.no, got, tt.want)
		}
	}
}

// bulletinServer serves a business with two untitled bills, and the Bulletin
// rows of vote 33424 once published is set.
func bulletinServer(t *testing.T, published *bool) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := r.URL.Query().Get("$filter")
		switch r.URL.Path {
		case "/Vote/$count":
			_, _ = w.Write([]byte("3"))
		case "/Transcript":
			var rows []transcriptDTO
			id, sub := "33424", "83357"
			switch {
			case !*published:
			case strings.Contains(f, "VoteId eq '33424'"):
				rows = []transcriptDTO{{IdSubject: sub, VoteId: &id, SortOrder: 20, Text: ptr(voteRow)}}
			case strings.Contains(f, "IdSubject eq 83357"):
				rows = []transcriptDTO{
					{IdSubject: sub, SortOrder: 3, Text: ptr(headingRow)},
					{IdSubject: sub, SortOrder: 19, Text: ptr(`<pd_text><p><b>1.</b>[NB]<b>Bundesbeschluss Ia über den Voranschlag für das Jahr 2027</b></p></pd_text>`)},
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"d": map[string]any{"results": rows}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(testJurisdiction)
	c.SetBaseURL(srv.URL)
	c.retryDelay = 0
	return c
}

func ptr(s string) *string { return &s }

// invertedVote is 39162 as the service serves it: 113 Ja for the majority's
// proposal to reject the Voranschlag 2027.
func invertedVote(c *Client) []votes.Vote {
	yes, no := 113, 65
	v := votes.Vote{
		SourceID: "39162",
		Date:     time.Date(2026, 12, 3, 16, 14, 0, 0, time.UTC),
		Subtitle: "Gesamtabstimmung",
		Yes:      &yes, No: &no,
		Decision: decisionFor(yes, no),
		Affair:   votes.Affair{Number: "26.041", ID: "20260041", Title: "Voranschlag 2027"},
		MemberVotes: []votes.MemberVote{
			{Name: "A", Fraktion: "SVP", Choice: "Ja"},
			{Name: "B", Fraktion: "Mitte-EVP", Choice: "Nein"},
		},
	}
	c.labels[v.SourceID] = voteLabel{
		registration: "33424",
		billNumber:   1,
		meaningYes:   "Antrag der Mehrheit (Ablehnung der Vorlage)",
		meaningNo:    "Antrag der Minderheit Kaufmann (Annahme der Vorlage)",
	}
	return []votes.Vote{v}
}

// A plainly put vote on an untitled bill waits for the decree's name.
func TestLabel_WaitsForTheDecreeTitle(t *testing.T) {
	published := false
	c := bulletinServer(t, &published)
	group := invertedVote(c)
	c.labels["39162"] = voteLabel{registration: "33424", billNumber: 1, meaningYes: "Annahme der Vorlage", meaningNo: "Ablehnung der Vorlage"}
	c.now = func() time.Time { return group[0].Date.Add(3 * time.Hour) }

	if c.label(group) {
		t.Fatal("posted before the Bulletin named the decree")
	}
}

// An inverted vote waits for the Bulletin's count even where the service
// titles its bill.
func TestLabel_InvertedVoteWaitsForTheCount(t *testing.T) {
	published := false
	c := bulletinServer(t, &published)
	group := invertedVote(c)
	l := c.labels["39162"]
	l.bill = "Bundesbeschluss Ia über den Voranschlag für das Jahr 2027"
	c.labels["39162"] = l
	c.now = func() time.Time { return group[0].Date.Add(3 * time.Hour) }

	if c.label(group) {
		t.Fatal("posted an inverted vote before the Bulletin confirmed its count")
	}
}

func TestLabel_ReadsTheBulletin(t *testing.T) {
	published := true
	c := bulletinServer(t, &published)
	group := invertedVote(c)
	c.now = func() time.Time { return group[0].Date.Add(3 * time.Hour) }

	if !c.label(group) {
		t.Fatal("held although the Bulletin is out and agrees")
	}
	v := group[0]
	if got, want := v.Subtitle, "Gesamtabstimmung: Voranschlag 2027"; got != want {
		t.Errorf("subtitle = %q, want %q", got, want)
	}
	if *v.Yes != 65 || *v.No != 113 || v.Decision != "abgelehnt" {
		t.Errorf("result = %d:%d %s, want 65:113 abgelehnt", *v.Yes, *v.No, v.Decision)
	}
	if v.MemberVotes[0].Choice != "Nein" || v.MemberVotes[1].Choice != "Ja" {
		t.Errorf("member choices not swapped: %+v", v.MemberVotes)
	}
	if got, want := v.Question, "Ja: Annahme der Vorlage (die Kommissionsmehrheit beantragte Ablehnung)"; got != want {
		t.Errorf("question = %q, want %q", got, want)
	}
	if got, want := v.BulletinURL, "https://www.parlament.ch/de/ratsbetrieb/amtliches-bulletin/amtliches-bulletin-die-verhandlungen?SubjectId=83357"; got != want {
		t.Errorf("bulletin = %q, want %q", got, want)
	}
}

// A count that disagrees with the Bulletin's is held: it is the one check
// that the reading of Ja was right.
func TestLabel_HoldsWhenTheBulletinDisagrees(t *testing.T) {
	published := true
	c := bulletinServer(t, &published)
	group := invertedVote(c)
	c.labels["39162"] = voteLabel{registration: "33424", billNumber: 1, meaningYes: "Annahme der Vorlage", meaningNo: "Ablehnung der Vorlage"}
	c.now = func() time.Time { return group[0].Date.Add(3 * time.Hour) }

	if c.label(group) {
		t.Error("posted 113:65 for a vote the Bulletin counts 65 for and 113 against")
	}
}

func TestLabel_PostsWithoutTheBulletinOnceTheWaitIsOver(t *testing.T) {
	published := false
	c := bulletinServer(t, &published)
	group := invertedVote(c)
	c.now = func() time.Time { return group[0].Date.Add(bulletinWait) }

	if !c.label(group) {
		t.Fatal("still held after bulletinWait")
	}
	v := group[0]
	if got, want := v.Subtitle, "Gesamtabstimmung: Vorlage 1"; got != want {
		t.Errorf("subtitle = %q, want %q", got, want)
	}
	if *v.Yes != 65 || v.Decision != "abgelehnt" {
		t.Errorf("result = %d:%d %s, want it read from the meanings, 65:113 abgelehnt", *v.Yes, *v.No, v.Decision)
	}
	if v.BulletinURL != "" {
		t.Errorf("bulletin link %q for a vote not in the Bulletin", v.BulletinURL)
	}
}
