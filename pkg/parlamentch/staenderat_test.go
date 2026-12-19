package parlamentch

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The protocols in testdata/staenderat are the Parlamentsdienste's own:
//
//   - 8253, the Gesamtabstimmung on 25.058 (LSVA), 03.06.2026, 35:8:0;
//   - 8618, the Schlussabstimmung on the same bill, 02.10.2026, 37:0:8;
//   - 8707, a vote on a position of the Voranschlag 2027 (26.041), whose
//     protocol lists "Gmür-" and "Schönenberger" on two lines;
//   - 8761, the Gesamtabstimmung on 26.059, 10.12.2026, taken with a seat
//     vacant (45 lines) and with the legend's last line broken across a page.
func readProtocol(t *testing.T, id string) *srProtocol {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "staenderat", id+".pdf"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := parseSRProtocol(data)
	if err != nil {
		t.Fatalf("protocol %s: %v", id, err)
	}
	return p
}

func TestParseSRProtocol(t *testing.T) {
	tests := []struct {
		id       string
		business string
		bill     int64
		subject  string
		at       string
		yes      string
		totals   map[string]int
		rows     int
	}{
		{"8253", "25.058", 1, "Gesamtabstimmung", "03.06.2026 10:00", "Annahme",
			map[string]int{"+": 35, "-": 8, "=": 0, "E": 0, "0": 2, "P": 1}, 46},
		{"8618", "25.058", 1, "Schlussabstimmung", "02.10.2026 08:21", "Annahme des Bundesgesetzes",
			map[string]int{"+": 37, "-": 0, "=": 8, "E": 0, "0": 0, "P": 1}, 46},
		{"8707", "26.041", 1, "Bundesversammlung", "08.12.2026 09:35", "Antrag der Kommission",
			map[string]int{"+": 20, "-": 25, "=": 0, "E": 0, "0": 0, "P": 1}, 46},
		{"8761", "26.059", 1, "Gesamtabstimmung", "10.12.2026 10:10", "Annahme des Bundesbeschlusses",
			map[string]int{"+": 35, "-": 5, "=": 0, "E": 0, "0": 4, "P": 1}, 45},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			p := readProtocol(t, tt.id)
			if got := p.Business; got != tt.business {
				t.Errorf("business = %q, want %q", got, tt.business)
			}
			if p.Bill != tt.bill {
				t.Errorf("bill = %d, want %d", p.Bill, tt.bill)
			}
			if got := p.Ref; got == 0 || got != mustAtoi(t, tt.id) {
				t.Errorf("ref = %d, want %s", got, tt.id)
			}
			if p.Subject != tt.subject {
				t.Errorf("subject = %q, want %q", p.Subject, tt.subject)
			}
			if got := p.Time.Format("02.01.2006 15:04"); got != tt.at {
				t.Errorf("time = %s, want %s", got, tt.at)
			}
			if p.Time.Location() != zurich {
				t.Errorf("time is in %v, want Europe/Zurich", p.Time.Location())
			}
			if p.MeaningYes != tt.yes {
				t.Errorf("meaning of Ja = %q, want %q", p.MeaningYes, tt.yes)
			}
			for m, n := range tt.totals {
				if p.Totals[m] != n {
					t.Errorf("legend %q = %d, want %d", m, p.Totals[m], n)
				}
			}
			if len(p.Rows) != tt.rows {
				t.Errorf("%d member lines, want %d", len(p.Rows), tt.rows)
			}
		})
	}
}

func mustAtoi(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	for _, r := range s {
		n = n*10 + int64(r-'0')
	}
	return n
}

// A surname too long for its column wraps onto a line of its own, which has
// to be joined back or the member cannot be found on the roster.
func TestParseSRProtocol_WrappedSurname(t *testing.T) {
	p := readProtocol(t, "8707")
	for _, r := range p.Rows {
		if strings.HasPrefix(r.LastName, "Gmür") {
			if r.LastName != "Gmür-Schönenberger" || r.FirstName != "Andrea" || r.Canton != "LU" {
				t.Errorf("got %+v, want Gmür-Schönenberger Andrea LU", r)
			}
			return
		}
	}
	t.Error("Gmür-Schönenberger not found")
}

// A protocol whose lines do not add up to its legend is refused: posting it
// would state a tally the record does not support.
func TestSRProtocolCheck_RefusesAMismatch(t *testing.T) {
	p := readProtocol(t, "8253")
	p.Rows = p.Rows[1:]
	if err := p.check(); err == nil {
		t.Error("a protocol missing a member line passed the check")
	}
	p = readProtocol(t, "8253")
	delete(p.Totals, "P")
	if err := p.check(); err == nil {
		t.Error("a protocol missing a legend line passed the check")
	}
}

func TestParseSRProtocol_RefusesGarbage(t *testing.T) {
	if _, err := parseSRProtocol([]byte("%PDF-1.4 not really")); err == nil {
		t.Error("garbage parsed")
	}
}

func TestSRVoteKind(t *testing.T) {
	for subject, want := range map[string]string{
		"Gesamtabstimmung":                   "Gesamtabstimmung",
		"Gesamtabstimmung Bundesbeschluss 2": "Gesamtabstimmung",
		"Schlussabstimmung":                  "Schlussabstimmung",
		"Vote sur l'ensemble":                "Gesamtabstimmung",
		"Vote sur l’ensemble arrêté 2":       "Gesamtabstimmung",
		"Vote final":                         "Schlussabstimmung",
		"Vote sur l'entrée en matière":       "",
		"Art. 2":                             "",
		"Abstimmung über die Motion":         "",
		"":                                   "",
	} {
		if got := srVoteKind(subject); got != want {
			t.Errorf("srVoteKind(%q) = %q, want %q", subject, got, want)
		}
	}
}

var srBusiness = regexp.MustCompile(`^/Business\(ID=(\d+),`)

// newTestStaenderat serves the recorded Bulletin rows, roster, businesses and
// protocols. Vote 8761's Bulletin row is served twice, to exercise
// FetchRecent's guard against it, and a fifth row names vote 9999, whose
// protocol is not online.
func newTestStaenderat(t *testing.T) (*Staenderat, *[]string) {
	return newTestStaenderatOf(t, "transcript.json")
}

// newTestStaenderatOf is newTestStaenderat serving the Bulletin rows of the
// named file; only transcript.json's gain the two extra rows.
func newTestStaenderatOf(t *testing.T, transcript string) (*Staenderat, *[]string) {
	t.Helper()
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path+"?"+r.URL.RawQuery)
		dir := filepath.Join("testdata", "staenderat")
		serve := func(name string) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
		}
		switch p := r.URL.Path; {
		case strings.HasPrefix(p, "/poly/AbstimmungSR/52/out/Abstimmung_52_"):
			serve(strings.TrimSuffix(strings.TrimPrefix(p, "/poly/AbstimmungSR/52/out/Abstimmung_52_"), ".pdf") + ".pdf")
		case p == "/Transcript":
			data, _ := os.ReadFile(filepath.Join(dir, transcript))
			if transcript != "transcript.json" {
				_, _ = w.Write(data)
				return
			}
			extra := `{"ID":"999999","VoteId":"9999","IdSession":"5216","MeetingDate":"20261211","VoteBusinessNumber":20260059,"VoteBusinessShortNumber":"26.059","VoteBusinessTitle":"x"},` +
				`{"ID":"425988","VoteId":"8761","IdSession":"5216","MeetingDate":"20261210","VoteBusinessNumber":20260059,"VoteBusinessShortNumber":"26.059","VoteBusinessTitle":"x"},`
			s := strings.Replace(string(data), "[", "["+extra, 1)
			_, _ = w.Write([]byte(s))
		case p == "/Transcript/$count":
			_, _ = w.Write([]byte("12"))
		case p == "/Bill/$count":
			_, _ = w.Write([]byte("0"))
		case p == "/Session":
			lp := map[string]string{"5214": "52", "5215": "52", "5216": "52"}
			id := regexp.MustCompile(`ID eq (\d+)`).FindStringSubmatch(r.URL.Query().Get("$filter"))
			if id == nil || lp[id[1]] == "" {
				_, _ = w.Write([]byte(`{"d":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"d":[{"LegislativePeriodNumber":` + lp[id[1]] + `}]}`))
		case p == "/MemberCouncil":
			serve("members.json")
		case p == "/BusinessRole":
			_, _ = w.Write([]byte(`{"d":{"results":[]}}`))
		default:
			m := srBusiness.FindStringSubmatch(p)
			if m == nil {
				http.NotFound(w, r)
				return
			}
			serve("business_" + m[1] + ".json")
		}
	}))
	t.Cleanup(srv.Close)

	s := NewStaenderat(votes.Jurisdiction{Key: "staenderat", Name: "Ständerat", ShortName: "Ständerat"})
	s.SetBaseURL(srv.URL)
	s.SetProtocolBase(srv.URL + "/poly/AbstimmungSR")
	s.c.retryDelay = 0
	return s, &requests
}

func TestStaenderat_FetchRecent(t *testing.T) {
	s, requests := newTestStaenderat(t)
	vs, err := s.FetchRecent(50)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, v := range vs {
		ids = append(ids, v.SourceID)
	}
	want := "sr-52-9999 sr-52-8761 sr-52-8707 sr-52-8618 sr-52-8253"
	if got := strings.Join(ids, " "); got != want {
		t.Errorf("fetched %s, want %s (each vote once, newest row first)", got, want)
	}
	// The filter picks the candidates on the server, in German.
	path, raw, _ := strings.Cut((*requests)[0], "?")
	q, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/Transcript" || q.Get("$filter") != srCandidateFilter || q.Get("$orderby") != "ID desc" {
		t.Errorf("Bulletin asked %s with %v", path, q)
	}
	v := vs[3]
	if v.Number != "8618" || v.Affair.Number != "25.058" || v.Affair.ID != "20250058" {
		t.Errorf("8618 mapped as %+v", v)
	}
	if want := "https://www.parlament.ch/de/ratsbetrieb/suche-curia-vista/geschaeft?AffairId=20250058"; v.SourceURL != want {
		t.Errorf("SourceURL = %s, want %s", v.SourceURL, want)
	}
}

func TestStaenderat_GroupByAffair(t *testing.T) {
	s, _ := newTestStaenderat(t)
	vs, err := s.FetchRecent(50)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := s.GroupByAffair(vs)
	if err != nil {
		t.Fatal(err)
	}

	// 9999 has no protocol yet and 8707 is no overall or final vote; the
	// rest are one group each, oldest first.
	var got []string
	for _, g := range groups {
		for _, v := range g {
			got = append(got, v.Number)
		}
		if len(g) != 1 {
			t.Errorf("group of %d votes, want 1", len(g))
		}
	}
	if strings.Join(got, " ") != "8253 8618 8761" {
		t.Fatalf("posted %v, want 8253 8618 8761", got)
	}

	gesamt, schluss, vacant := groups[0][0], groups[1][0], groups[2][0]

	if gesamt.Subtitle != "Gesamtabstimmung" || schluss.Subtitle != "Schlussabstimmung" {
		t.Errorf("subtitles %q and %q", gesamt.Subtitle, schluss.Subtitle)
	}
	if want := time.Date(2026, 10, 2, 8, 21, 35, 0, zurich); !schluss.Date.Equal(want) {
		t.Errorf("8618 dated %v, want %v (the protocol's time)", schluss.Date, want)
	}
	if schluss.Title != "Leistungsabhängige Schwerverkehrsabgabe LSVA. Weiterentwicklung. Teilrevision SVAG" {
		t.Errorf("title %q, want the business's", schluss.Title)
	}
	if schluss.Affair.Type != "Geschäft des Bundesrates" {
		t.Errorf("type %q", schluss.Affair.Type)
	}
	if want := "https://www.parlament.ch/poly/AbstimmungSR/52/out/Abstimmung_52_8618.pdf"; SRProtocolURL(52, 8618) != want {
		t.Errorf("SRProtocolURL = %s, want %s", SRProtocolURL(52, 8618), want)
	}

	check := func(v votes.Vote, yes, no, abst, absent int, decision string, members int) {
		t.Helper()
		if *v.Yes != yes || *v.No != no || *v.Abstention != abst || *v.Absent != absent {
			t.Errorf("%s: %d:%d:%d, %d absent; want %d:%d:%d, %d", v.Number, *v.Yes, *v.No, *v.Abstention, *v.Absent, yes, no, abst, absent)
		}
		if v.Decision != decision {
			t.Errorf("%s: decision %q, want %q", v.Number, v.Decision, decision)
		}
		// The President is left out of the member list, as the Nationalrat's
		// chair is.
		if len(v.MemberVotes) != members {
			t.Errorf("%s: %d member votes, want %d", v.Number, len(v.MemberVotes), members)
		}
		if !votes.IsBreakdownComplete(v) {
			t.Errorf("%s: member list does not account for the totals", v.Number)
		}
	}
	check(gesamt, 35, 8, 0, 2, "angenommen", 45)
	check(schluss, 37, 0, 8, 0, "angenommen", 45)
	check(vacant, 35, 5, 0, 4, "angenommen", 44)

	fraktion := map[string]string{}
	for _, m := range vacant.MemberVotes {
		fraktion[m.Name] = m.Fraktion
	}
	for name, want := range map[string]string{
		"Andrea Gmür-Schönenberger": "Mitte-EVP",
		"Daniel Jositsch":           "Fraktionslos",
		"Mauro Poggia":              "SVP",
	} {
		if fraktion[name] != want {
			t.Errorf("%s: Fraktion %q, want %q", name, fraktion[name], want)
		}
	}
	// Marco Chiesa left on 09.12.2026. The roster still names him for 8618,
	// or its member list would have been dropped above, and not for 8761.
	if _, ok := fraktion["Marco Chiesa"]; ok {
		t.Error("Chiesa is on the 10.12.2026 vote")
	}
	chiesa := false
	for _, m := range schluss.MemberVotes {
		chiesa = chiesa || m.Name == "Marco Chiesa"
	}
	if !chiesa {
		t.Error("Chiesa is missing from the 02.10.2026 vote")
	}
}

// The Ständerat's posts carry the bill's status card and the business's
// summary, as the Nationalrat's do.
func TestStaenderat_ProcessAndSummary(t *testing.T) {
	var src votes.Source = NewStaenderat(votes.Jurisdiction{Key: "staenderat"})
	if _, ok := src.(votes.ProcessSource); !ok {
		t.Error("Staenderat is no ProcessSource")
	}
	if _, ok := src.(votes.SummarySource); !ok {
		t.Error("Staenderat is no SummarySource")
	}
}

func TestSRPlainMeaning(t *testing.T) {
	for _, tt := range []struct {
		yes, no string
		plain   bool
	}{
		{"Annahme", "Ablehnung", true},
		{"Annahme des Bundesgesetzes", "Ablehnung", true},
		{"Annahme der Verordnung der Bundesversammlung", "Ablehnung", true},
		{"Antrag der Mehrheit (festhalten)", "Antrag der Minderheit", false},
		{"Ablehnung des Entwurfs", "Annahme des Entwurfs", false},
	} {
		if got := srPlainMeaning(tt.yes, tt.no); got != tt.plain {
			t.Errorf("srPlainMeaning(%q, %q) = %v, want %v", tt.yes, tt.no, got, tt.plain)
		}
	}
}

// A run builds one source per platform. The second must not download the
// protocols the first already read, and must refuse or post exactly what the
// first did.
func TestStaenderat_ProtocolsAreReadOncePerRun(t *testing.T) {
	first, requests := newTestStaenderat(t)
	second := NewStaenderat(first.Jurisdiction())
	second.c.baseURL, second.protocolBase, second.c.retryDelay = first.c.baseURL, first.protocolBase, 0

	var posted [2]string
	for i, s := range []*Staenderat{first, second} {
		vs, err := s.FetchRecent(50)
		if err != nil {
			t.Fatal(err)
		}
		groups, err := s.GroupByAffair(vs)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range groups {
			for _, v := range g {
				posted[i] += v.SourceID + " "
			}
		}
	}
	if posted[0] != posted[1] {
		t.Errorf("first source posted %q, second %q", posted[0], posted[1])
	}
	downloads := map[string]int{}
	for _, r := range *requests {
		if strings.HasPrefix(r, "/poly/") {
			downloads[r]++
		}
	}
	for path, n := range downloads {
		// Only a protocol not yet online is asked for again.
		if n > 1 && !strings.Contains(path, "9999") {
			t.Errorf("%s downloaded %d times", path, n)
		}
	}
	if len(downloads) == 0 {
		t.Fatal("no protocol was downloaded")
	}
}

// Votes on filed business: 8650 is on one paragraph of a motion and decides
// nothing whole; 8763 rejects a motion, its majority's proposal put to Ja;
// 8767 rejects a postulate the Bundesrat opposed; 8682 gives a parliamentary
// initiative no leave; 8705's meanings name only who proposed, so it is posted
// without a verdict.
func TestStaenderat_FiledBusiness(t *testing.T) {
	s, _ := newTestStaenderatOf(t, "transcript_filed.json")
	vs, err := s.FetchRecent(50)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := s.GroupByAffair(vs)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]votes.Vote{}
	for _, g := range groups {
		for _, v := range g {
			got[v.Number] = v
		}
	}
	if _, ok := got["8650"]; ok || len(got) != 4 {
		t.Fatalf("posted %d votes (%v), want 8682, 8705, 8763 and 8767", len(got), got)
	}
	// No verdict: the formatter falls back to Decision where Outcome is
	// empty, and the Ja side's tally says nothing about the motion here.
	if v := got["8705"]; v.Decision != "" || v.Outcome != "" || v.Question != "Ja: Proposition de la commission et Conseil fédéral" {
		t.Errorf("8705: decision %q, outcome %q, question %q; want no verdict and the meaning as printed", v.Decision, v.Outcome, v.Question)
	}
	for _, c := range []struct {
		id, kind, decision, outcome, question string
	}{
		{"8763", "Motion", "angenommen", "abgelehnt", "Ja: Ablehnung der Motion"},
		{"8767", "Postulat", "abgelehnt", "abgelehnt", "Ja: Annahme des Postulats"},
		{"8682", "Parlamentarische Initiative", "angenommen", "keine Folge gegeben", "Ja: keine Folge geben"},
	} {
		v := got[c.id]
		if v.Affair.Type != c.kind || v.Decision != c.decision || v.Outcome != c.outcome {
			t.Errorf("%s: %q, decision %q, outcome %q; want %q, %q, %q", c.id, v.Affair.Type, v.Decision, v.Outcome, c.kind, c.decision, c.outcome)
		}
		if v.Question != c.question {
			t.Errorf("%s: question %q, want %q", c.id, v.Question, c.question)
		}
		if v.Subtitle != "" || v.Affair.VoteCount != 0 {
			t.Errorf("%s: subtitle %q and vote count %d, want neither", c.id, v.Subtitle, v.Affair.VoteCount)
		}
		if !votes.IsBreakdownComplete(v) {
			t.Errorf("%s: member list does not account for the totals", c.id)
		}
	}
}

// A protocol written in French is posted as a German one is. On 16.12.2026,
// 8830 rejected the motion 25.3274 with Ja standing for "rejeter", 22:21 by
// the President's vote, and 8835 adopted the postulate 26.3658.
func TestStaenderat_FiledBusinessInFrench(t *testing.T) {
	s, _ := newTestStaenderatOf(t, "transcript_french.json")
	vs, err := s.FetchRecent(50)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := s.GroupByAffair(vs)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, g := range groups {
		for _, v := range g {
			got[v.Number] = fmt.Sprintf("%s %s | %d:%d | %s | %s", v.Affair.Type, v.Affair.Number, *v.Yes, *v.No, v.Outcome, v.Question)
		}
	}
	for n, want := range map[string]string{
		"8830": "Motion 25.3274 | 22:21 | abgelehnt | Ja: Ablehnung der Motion",
		"8835": "Postulat 26.3658 | 36:3 | angenommen | Ja: Annahme des Postulats",
	} {
		if got[n] != want {
			t.Errorf("%s: got %q, want %q", n, got[n], want)
		}
	}
}

// The Gegenstand decides a filed business only where it names the whole of
// one, in either language.
func TestDecidesFiled(t *testing.T) {
	for subject, want := range map[string]bool{
		"Abstimmung über die Motion":                        true,
		"Abstimmung über die Motion / Vote sur la motion":   true,
		"Vote sur la motion":                                true,
		"Vote sur le postulat":                              true,
		"Vote sur l'initiative parlementaire":               true,
		"Vote sur l’initiative cantonale":                   true,
		"Abstimmung über Punkt 1 der Motion":                false,
		"Vote sur le chiffre 1 de la motion":                false,
		"Vote sur les motions":                              false,
		"Vote sur l'entrée en matière":                      false,
		"Vote sur la motion d'ordre":                        false,
		"Abstimmung über den Antrag der Einigungskonferenz": false,
	} {
		if got := decidesFiled(subject); got != want {
			t.Errorf("%q decides a filed business: %v, want %v", subject, got, want)
		}
	}
}

// jointDebate serves the Bulletin's rows for 10.12.2026, which has votes 8763
// and 8765 both on 25.3246; 8765's protocol names 26.4070, a motion the
// chamber adopted after rejecting 25.3246.
func jointDebate(t *testing.T) (*Staenderat, []votes.Vote) {
	t.Helper()
	s, _ := newTestStaenderatOf(t, "transcript_joint.json")
	vs, err := s.FetchRecent(50)
	if err != nil {
		t.Fatal(err)
	}
	return s, vs
}

// Votes of a joint debate are each posted on the business their protocol
// names, in a group of their own, so that neither's outcome reads as the
// other's.
func TestStaenderat_JointDebate(t *testing.T) {
	s, vs := jointDebate(t)
	groups, err := s.GroupByAffair(vs)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, g := range groups {
		if len(g) != 1 {
			t.Errorf("%d votes on %s, want 1", len(g), g[0].Affair.Number)
		}
		v := g[0]
		if v.Title != v.Affair.Title || v.SourceURL != v.Affair.URL || v.GroupURL != v.Affair.URL {
			t.Errorf("%s: vote and affair disagree: %+v", v.Number, v)
		}
		got[v.Number] = strings.Join([]string{v.Affair.Number, v.Affair.ID, v.Affair.Title, v.Affair.URL, v.Outcome}, " | ")
	}
	const u = "https://www.parlament.ch/de/ratsbetrieb/suche-curia-vista/geschaeft?AffairId="
	for n, want := range map[string]string{
		"8763": "25.3246 | 20253246 | Einführung einer Obergrenze für die Anzahl Personal-Vollzeitäquivalente (FTE) beim Bund | " + u + "20253246 | abgelehnt",
		"8765": "26.4070 | 20264070 | Moratorium jetzt. Keine plafonderhöhenden Mehrausgaben im Personalbereich 2028-2031 | " + u + "20264070 | angenommen",
	} {
		if got[n] != want {
			t.Errorf("%s:\n got %s\nwant %s", n, got[n], want)
		}
	}
}

// The Bulletin's title is the other motion's, so a vote moved to its own
// business is refused rather than posted under it when no title is to be had.
func TestStaenderat_JointDebateWithoutTitle(t *testing.T) {
	s, vs := jointDebate(t)
	s.titles[20264070] = ""
	if _, err := s.GroupByAffair(vs); err == nil || !strings.Contains(err.Error(), "26.4070") {
		t.Errorf("err = %v, want one naming 26.4070", err)
	}
}

func TestBusinessID(t *testing.T) {
	for short, want := range map[string]int64{"25.3246": 20253246, "25.058": 20250058, "16.484": 20160484, "99.3001": 19993001} {
		if got, err := businessID(short); err != nil || got != want {
			t.Errorf("businessID(%q) = %d, %v; want %d", short, got, err, want)
		}
	}
	if _, err := businessID("253246"); err == nil {
		t.Error("a number without a year was read")
	}
}

func TestSRMeaningSide(t *testing.T) {
	for _, c := range []struct {
		meaning, kind string
		want          side
	}{
		{"Antrag des Motionärs (Annahme)", typeMotion, sideFor},
		{"Antrag des Bundesrates (Ablehnung)", typeMotion, sideAgainst},
		{"Antrag der Mehrheit (Ablehnung der Motion)", typeMotion, sideAgainst},
		{"Antrag der Postulantin (Annahme)", typePostulat, sideFor},
		{"Antrag der Mehrheit (keine Folge geben)", typeParlIv, sideAgainst},
		{"Antrag Gapany (Folge geben)", typeParlIv, sideFor},
		// Part of the motion, a changed text, a proposal named only by its
		// author, and a motion turned into a postulate are not read.
		{"Antrag der Minderheit (Annahme von Punkt 1 und Ablehnung von Punkt", typeMotion, sideUnknown},
		{"Antrag der Mehrheit (Annahme in abgeänderter Form und Ablehnung)", typeMotion, sideUnknown},
		{"Antrag der Postulantin", typePostulat, sideUnknown},
		{"Antrag der Kommission (Annahme des Postulats)", typeMotion, sideUnknown},
		{"Antrag der Kommission (Festhalten)", typeMotion, sideUnknown},
	} {
		if got := srMeaningSide(c.meaning, c.kind); got != c.want {
			t.Errorf("srMeaningSide(%q, %s) = %v, want %v", c.meaning, c.kind, got, c.want)
		}
	}
}

// Each protocol asked for writes a latency line (#201): pending while it is
// not online, online with the vote's time once it is read.
func TestStaenderat_ProtocolLatencyLines(t *testing.T) {
	var out strings.Builder
	latency.Out = &out
	t.Cleanup(func() { latency.Out = os.Stdout })

	s, _ := newTestStaenderat(t)
	vs, err := s.FetchRecent(50)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GroupByAffair(vs); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"latency event=protocol body=staenderat vote=sr-52-9999 state=pending seen=",
		"latency event=protocol body=staenderat vote=sr-52-8761 state=online voted=2026-12-10T09:10:25Z seen=",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no line %q in\n%s", want, out.String())
		}
	}
}

// Observe keeps the statuses and resolutions from since's day on, and dates a
// resolution, which the service records as a day, by that day in Zürich.
func newObserveClient(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/BusinessStatus":
			_, _ = w.Write([]byte(`{"d":[` +
				`{"BusinessStatusId":202,"BusinessStatusName":"Eingereicht","BusinessStatusDate":"/Date(1770000000000)/"},` +
				`{"BusinessStatusId":208,"BusinessStatusName":"In Kommission des Nationalrats","BusinessStatusDate":"/Date(1796892524000)/","Modified":"/Date(1796978930000)/"}]}`))
		case "/Bill":
			_, _ = w.Write([]byte(`{"d":[{"ID":"b1","BillNumber":1,"BillType":1}]}`))
		case "/Resolution":
			_, _ = w.Write([]byte(`{"d":[` +
				`{"ResolutionId":20,"ResolutionText":"Annahme","ResolutionDate":"/Date(1770000000000)/"},` +
				`{"ResolutionId":62,"ResolutionText":"Beschluss gemäss Entwurf","CouncilName":"Ständerat","ResolutionDate":"/Date(1796860800000)/"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(votes.Jurisdiction{Key: "staenderat"})
	c.SetBaseURL(srv.URL)
	c.retryDelay = 0
	return c
}

func TestObserve(t *testing.T) {
	c := newObserveClient(t)
	// Later in the day than the status is stamped: the day counts.
	since := time.Date(2026, 12, 10, 12, 0, 0, 0, zurich)
	obs, err := c.Observe(20260059, since)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range obs {
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s %s %s %d", o.Kind, o.Name, o.At.In(zurich).Format("02.01.2006 15:04"), o.Council, o.Bill)))
	}
	want := "status In Kommission des Nationalrats 10.12.2026 08:48  0 | resolution Beschluss gemäss Entwurf 10.12.2026 00:00 Ständerat 1"
	if strings.Join(got, " | ") != want {
		t.Errorf("observed %q, want %q", strings.Join(got, " | "), want)
	}
}

type stubSource struct{ vs []votes.Vote }

func (s stubSource) FetchRecent(int) ([]votes.Vote, error)              { return s.vs, nil }
func (s stubSource) GroupByAffair([]votes.Vote) ([][]votes.Vote, error) { return nil, nil }
func (s stubSource) Jurisdiction() votes.Jurisdiction                   { return votes.Jurisdiction{Key: "staenderat"} }

// The window is counted in days: the Bulletin dates a Ständerat vote at its
// sitting's midnight, so a vote at 10:10 three days ago is kept although its
// midnight is outside a window that starts at 20:00. A vote a day older is
// not. Lines carry the vote's day, and a resolution's chamber and bill.
func TestLogRecentBusiness(t *testing.T) {
	var out strings.Builder
	latency.Out = &out
	latency.Now = func() time.Time { return time.Date(2026, 12, 12, 20, 0, 0, 0, zurich) }
	t.Cleanup(func() { latency.Out, latency.Now = os.Stdout, time.Now })

	src := stubSource{[]votes.Vote{
		{SourceID: "sr-52-8761", Date: time.Date(2026, 12, 9, 0, 0, 0, 0, zurich), Affair: votes.Affair{ID: "20260059", Number: "26.059"}},
		{SourceID: "sr-52-8700", Date: time.Date(2026, 12, 8, 0, 0, 0, 0, zurich), Affair: votes.Affair{ID: "20250058", Number: "25.058"}},
	}}
	if err := LogRecentBusiness(src, newObserveClient(t), 50, 72*time.Hour); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Contains(got, "25.058") {
		t.Errorf("a vote before the window was logged:\n%s", got)
	}
	for _, want := range []string{
		"latency event=business body=staenderat business=26.059 last_vote=sr-52-8761 vote_day=2026-12-09 kind=status code=208 name=\"In Kommission des Nationalrats\" at=2026-12-10T07:48:44Z modified=2026-12-11T07:48:50Z seen=",
		"kind=resolution code=62 name=\"Beschluss gemäss Entwurf\" at=2026-12-09T23:00:00Z council=Ständerat bill=1 seen=",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}
