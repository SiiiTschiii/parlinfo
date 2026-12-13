package parlamentch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/latency"
	"github.com/siiitschiii/parlinfo/pkg/voteposting/testfixtures"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The path fixtures are the service's answers to every query a card asks, by
// path and filter, recorded from ws.parlament.ch on the day named in each
// test. They hold the business's whole history, including what came after
// the vote each test posts, which the card has to leave out.
//
// PARLINFO_RECORD=1 go test -run TestBillPath ./pkg/parlamentch records them
// afresh.
func newPathClient(t *testing.T, name string) *Client {
	t.Helper()
	file := filepath.Join("testdata", "path", name+".json")
	record := os.Getenv("PARLINFO_RECORD") != ""
	answers := map[string]string{}
	// A recording adds to what earlier tests on the file recorded.
	if data, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(data, &answers); err != nil {
			t.Fatal(err)
		}
	} else if !record {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m := srProtocolPath.FindStringSubmatch(r.URL.Path); m != nil {
			data, err := os.ReadFile(filepath.Join("testdata", "staenderat", m[1]+".pdf"))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
			return
		}
		key := r.URL.Path + " " + r.URL.Query().Get("$filter")
		if record {
			resp, err := http.Get(DefaultBaseURL + r.URL.RequestURI())
			if err != nil {
				t.Errorf("recording %s: %v", key, err)
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("recording %s: %s", key, resp.Status)
			}
			answers[key] = string(body)
		}
		body, ok := answers[key]
		if !ok {
			t.Errorf("no recorded answer for %s", key)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(func() {
		srv.Close()
		if record {
			// Another client of the same test may have written the file
			// since this one read it.
			if data, err := os.ReadFile(file); err == nil {
				written := map[string]string{}
				if json.Unmarshal(data, &written) == nil {
					for k, v := range written {
						if _, ok := answers[k]; !ok {
							answers[k] = v
						}
					}
				}
			}
			data, _ := json.MarshalIndent(answers, "", " ")
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(file, append(data, '\n'), 0o644); err != nil {
				t.Error(err)
			}
		}
	})
	c := New(testJurisdiction)
	c.SetBaseURL(srv.URL)
	c.SetSRProtocolBase(srv.URL + "/poly/AbstimmungSR")
	c.retryDelay = 0
	return c
}

var srProtocolPath = regexp.MustCompile(`/poly/AbstimmungSR/\d+/out/Abstimmung_\d+_(\d+)\.pdf$`)

// TestBillPath_LSVA draws 25.058's four cards from the service's data, as
// recorded on 12.12.2026, and expects the benchmark's (#202): the
// Nationalrat's Gesamtabstimmung as Erstrat, the Ständerat's as Zweitrat, and
// the two Schlussabstimmungen of 02.10.2026, the Ständerat's first.
func TestBillPath_LSVA(t *testing.T) {
	tests := []struct {
		name  string
		group []votes.Vote
	}{
		{"Nationalrat Gesamtabstimmung", testfixtures.LSVANationalratGesamt()},
		{"Ständerat Gesamtabstimmung", testfixtures.LSVAStaenderatGesamt()},
		{"Ständerat Schlussabstimmung", testfixtures.LSVAStaenderatSchluss()},
		{"Nationalrat Schlussabstimmung", testfixtures.LSVANationalratSchluss()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newPathClient(t, "25058")
			want := tt.group[0].Affair.Process
			v := tt.group[0]
			v.Affair.Process = nil
			v.Affair.ID = "20250058"
			v.Affair.Type = typeFederalCouncil
			final := v.Subtitle == "Schlussabstimmung"

			var p *votes.Process
			var err error
			if strings.HasPrefix(v.Jurisdiction, "staenderat") {
				s := &Staenderat{c: c}
				kind := "Gesamtabstimmung"
				if final {
					kind = "Schlussabstimmung"
				}
				c.labels[v.SourceID] = voteLabel{subject: kind, meaningYes: "Annahme des Entwurfs", meaningNo: "Ablehnung des Entwurfs"}
				p, err = s.Process([]votes.Vote{v})
			} else {
				c.labels[v.SourceID] = voteLabel{billNumber: 1, meaningYes: "Adopter le projet", meaningNo: "Rejeter le projet"}
				p, err = c.Process([]votes.Vote{v})
			}
			if err != nil || p == nil {
				t.Fatalf("Process = %+v, %v", p, err)
			}
			if err := p.Validate(); err != nil {
				t.Errorf("invalid process: %v", err)
			}
			if got, want := stepLines(p.Steps), stepLines(want.Steps); got != want {
				t.Errorf("steps =\n%s\nwant\n%s", got, want)
			}
			if p.Next != want.Next || p.StatusLabel != want.StatusLabel || p.VoteAbout != want.VoteAbout {
				t.Errorf("status %q next %q about %q\nwant %q %q %q", p.StatusLabel, p.Next, p.VoteAbout, want.StatusLabel, want.Next, want.VoteAbout)
			}
		})
	}
}

// The same four cards in French and Italian: every word is the post's
// language, and the cards tell the same path.
func TestBillPath_LSVAFrenchItalian(t *testing.T) {
	groups := [][]votes.Vote{
		testfixtures.LSVANationalratGesamt(), testfixtures.LSVAStaenderatGesamt(),
		testfixtures.LSVAStaenderatSchluss(), testfixtures.LSVANationalratSchluss(),
	}
	for _, lang := range []votes.Language{votes.French, votes.Italian} {
		for i, g := range groups {
			c := newPathClient(t, "25058")
			c.jurisdiction.Language = lang
			v := g[0]
			want := v.Affair.Process
			v.Affair.Process, v.Affair.ID, v.Affair.Type = nil, "20250058", typeFederalCouncil
			var p *votes.Process
			var err error
			if strings.HasPrefix(v.Jurisdiction, "staenderat") {
				kind := map[bool]string{true: "Schlussabstimmung", false: "Gesamtabstimmung"}[v.Subtitle == "Schlussabstimmung"]
				c.labels[v.SourceID] = voteLabel{subject: kind, meaningYes: "Annahme des Entwurfs", meaningNo: "Ablehnung des Entwurfs"}
				p, err = (&Staenderat{c: c}).Process([]votes.Vote{v})
			} else {
				c.labels[v.SourceID] = voteLabel{billNumber: 1, meaningYes: "Adopter le projet", meaningNo: "Rejeter le projet"}
				p, err = c.Process([]votes.Vote{v})
			}
			if err != nil || p == nil || p.Validate() != nil {
				t.Fatalf("%s card %d: Process = %+v, %v", lang, i+1, p, err)
			}
			if len(p.Steps) != len(want.Steps) {
				t.Errorf("%s card %d: %d steps, want %d", lang, i+1, len(p.Steps), len(want.Steps))
			}
			for j, st := range p.Steps {
				if germanWords.MatchString(st.Label + " " + st.Detail) {
					t.Errorf("%s card %d: German in step %d %+v", lang, i+1, j+1, st)
				}
				if j < len(want.Steps) && (st.State != want.Steps[j].State || st.Verdict != want.Steps[j].Verdict) {
					t.Errorf("%s card %d: step %d %+v, want the state of %+v", lang, i+1, j+1, st, want.Steps[j])
				}
			}
			if germanWords.MatchString(p.Next + " " + p.StatusLabel) {
				t.Errorf("%s card %d: German in %q %q", lang, i+1, p.StatusLabel, p.Next)
			}
		}
	}
}

func stepLines(steps []votes.ProcessStep) string {
	var b strings.Builder
	for _, s := range steps {
		b.WriteString(s.Label + " | " + s.Detail + " | " + string(rune('0'+int(s.State))) + string(rune('0'+int(s.Verdict))) + "\n")
	}
	return b.String()
}

// The same cards drawn before the service had recorded what followed each
// vote: the Ständerat's "Abweichung", its committee's close and the other
// chamber's Schlussabstimmung. A card says only what is certain then.
func TestBuildPath_BeforeTheServiceRecords(t *testing.T) {
	w, pw := pathWordsByLanguage[votes.German], processWordsByLanguage[votes.German]
	law := billDTO{BillNumber: 1, BillType: billTypeLaw}
	nr52 := &reading{council: councilNational, day: "2026-03-09", code: resolutionChangedDraft}

	t.Run("Zweitrat without its decision recorded", func(t *testing.T) {
		d := pathData{bill: law, stages: billStages{first: nr52}, abbr: [3]string{"", "KVF-N", "KVF-S"}}
		p, err := buildPath(w, pw, d, pathVote{council: councilStates, adopted: true, at: swiss(2026, 6, 3, 10, 0), fromFederalCouncil: true})
		if err != nil {
			t.Fatal(err)
		}
		got := stepLines(p.Steps)
		want := "Nationalrat | Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf | 00\n" +
			"Kommission des Ständerats | KVF-S · Vorberatung | 00\n" +
			"Ständerat | Zweitrat · 03.06.2026 · Gesamtabstimmung: angenommen | 11\n" +
			"Schlussabstimmungen beider Räte |  | 30\n"
		if got != want {
			t.Errorf("steps =\n%s\nwant\n%s", got, want)
		}
		if p.StatusLabel != pw.pendingHeading || p.Next != pw.pendingFinal {
			t.Errorf("line = %q %q, want the Schlussabstimmung pending", p.StatusLabel, p.Next)
		}
	})

	t.Run("Zweitrat agreeing", func(t *testing.T) {
		d := pathData{bill: law, stages: billStages{first: nr52}, today: &reading{council: councilStates, day: "2026-06-03", code: resolutionAgreed}}
		p, err := buildPath(w, pw, d, pathVote{council: councilStates, adopted: true, at: swiss(2026, 6, 3, 10, 0)})
		if err != nil {
			t.Fatal(err)
		}
		if cur := p.Steps[len(p.Steps)-2]; cur.Detail != "Zweitrat · 03.06.2026 · Gesamtabstimmung: angenommen, ohne Abweichungen" {
			t.Errorf("this vote's step = %+v", cur)
		}
		if last := p.Steps[len(p.Steps)-1]; last.Label != w.finalsBoth {
			t.Errorf("next = %+v, want the Schlussabstimmungen only", last)
		}
	})

	t.Run("first Schlussabstimmung, the other not held", func(t *testing.T) {
		d := pathData{bill: law, stages: billStages{first: nr52, second: &reading{council: councilStates, day: "2026-06-03", code: resolutionAgreed}}}
		p, err := buildPath(w, pw, d, pathVote{council: councilNational, final: true, adopted: true, at: swiss(2026, 6, 19, 9, 0), yes: 120, no: 70})
		if err != nil {
			t.Fatal(err)
		}
		got := stepLines(p.Steps)
		want := "Nationalrat | Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf | 00\n" +
			"Ständerat | Zweitrat · 03.06.2026 · angenommen, ohne Abweichungen | 00\n" +
			"Schlussabstimmung Nationalrat | 19.06.2026 · angenommen, 120:70 | 11\n" +
			"Schlussabstimmung Ständerat | 19.06.2026 | 30\n"
		if got != want {
			t.Errorf("steps =\n%s\nwant\n%s", got, want)
		}
		if p.Next != "Schlussabstimmung im Ständerat" {
			t.Errorf("Next = %q", p.Next)
		}
	})

	t.Run("a Rückweisung an den Bundesrat on the way", func(t *testing.T) {
		// The Ständerat sent the bill back before its first reading; the
		// Bundesrat returned it, and the Ständerat decided it as Zweitrat.
		d := pathData{bill: law, submitted: "2025-05-28", stages: billStages{
			first:  nr52,
			second: &reading{council: councilStates, day: "2026-09-15", code: resolutionAgreed},
			others: []reading{{council: councilStates, day: "2026-06-03", code: 34, text: "Rückweisung an den Bundesrat"}},
		}}
		p, err := buildPath(w, pw, d, pathVote{council: councilNational, final: true, adopted: true, at: swiss(2026, 12, 18, 9, 0), yes: 120, no: 70, fromFederalCouncil: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Validate(); err != nil {
			t.Fatal(err)
		}
		got := stepLines(p.Steps)
		want := "Bundesrat | 28.05.2025 · Botschaft | 00\n" +
			"Nationalrat | Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf | 00\n" +
			"Ständerat | 03.06.2026 · Rückweisung an den Bundesrat | 00\n" +
			"Ständerat | Zweitrat · 15.09.2026 · angenommen, ohne Abweichungen | 00\n" +
			"Schlussabstimmung Nationalrat | 18.12.2026 · angenommen, 120:70 | 11\n" +
			"Schlussabstimmung Ständerat | 18.12.2026 | 30\n"
		if got != want {
			t.Errorf("steps =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("a Sistierung between the differences and the conference", func(t *testing.T) {
		// Too long for the card: the Bundesrat goes, then the differences
		// and the conference merge, and the Sistierung between them stays.
		d := pathData{bill: law, submitted: "2025-05-28", stages: billStages{
			first:      nr52,
			second:     &reading{council: councilStates, day: "2026-06-03", code: resolutionDeviation},
			diffs:      []reading{{council: councilNational, day: "2026-09-16", code: resolutionDeviation}},
			conference: []reading{{council: councilNational, day: "2026-12-14", code: resolutionConference}, {council: councilStates, day: "2026-12-15", code: resolutionConference}},
			others:     []reading{{council: councilStates, day: "2026-09-21", code: 65, text: "Sistierung"}},
		}}
		p, err := buildPath(w, pw, d, pathVote{council: councilStates, final: true, adopted: true, at: swiss(2026, 12, 18, 8, 30), yes: 40, no: 3, fromFederalCouncil: true})
		if err != nil {
			t.Fatal(err)
		}
		got := stepLines(p.Steps)
		want := "Nationalrat | Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf | 00\n" +
			"Ständerat | Zweitrat · 03.06.2026 · angenommen, mit Abweichungen | 00\n" +
			"Differenzen und Einigungskonferenz | 16.09.–15.12.2026 · bereinigt | 00\n" +
			"Ständerat | 21.09.2026 · Sistierung | 00\n" +
			"Schlussabstimmung Ständerat | 18.12.2026 · angenommen, 40:3 | 11\n" +
			"Schlussabstimmung Nationalrat | 18.12.2026 | 30\n"
		if got != want {
			t.Errorf("steps =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("Schlussabstimmung rejected", func(t *testing.T) {
		d := pathData{bill: law, stages: billStages{first: nr52, second: &reading{council: councilStates, day: "2026-06-03", code: resolutionAgreed}}}
		p, err := buildPath(w, pw, d, pathVote{council: councilNational, final: true, at: swiss(2026, 6, 19, 9, 0), yes: 70, no: 120})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Validate(); err != nil {
			t.Fatal(err)
		}
		if cur := p.Steps[len(p.Steps)-1]; cur.State != votes.StepEnded || cur.Detail != "19.06.2026 · abgelehnt, 70:120" || p.Next != pw.done {
			t.Errorf("last step %+v, next %q; want the business ended", cur, p.Next)
		}
	})
}

func TestStagesOf(t *testing.T) {
	r := func(day string, council, code int) resolutionDTO {
		ts, _ := time.Parse("2006-01-02", day)
		return resolutionDTO{ResolutionDate: "/Date(" + strconv.FormatInt(ts.UnixMilli(), 10) + ")/", Council: council, ResolutionID: code}
	}
	at := swiss(2026, 12, 18, 9, 0)
	back := r("2026-06-01", 2, 34)
	back.ResolutionText = "Rückweisung an den Bundesrat"
	st, _, err := stagesOf([]resolutionDTO{r("2026-03-01", 1, 62), back}, pathVote{council: councilNational, final: true, at: at})
	if err != nil || st.second != nil || len(st.others) != 1 || st.others[0].text != "Rückweisung an den Bundesrat" {
		t.Errorf("stages = %+v, %v; want the Rückweisung as a decision of its own", st, err)
	}
	if _, _, err := stagesOf([]resolutionDTO{r("2026-03-01", 1, 62), r("2026-04-01", 1, 52)}, pathVote{council: councilNational, final: true, at: at}); err == nil {
		t.Error("a second reading of the Erstrat before the Zweitrat's read as a path")
	}
	st, _, err = stagesOf(
		[]resolutionDTO{
			r("2026-03-01", 1, 66), r("2026-03-02", 1, 62), r("2026-06-01", 2, 37), r("2026-09-01", 1, 3),
			r("2026-12-18", 2, 36), r("2026-12-18", 1, 36),
		}, pathVote{council: councilNational, final: true, at: at})
	if err != nil {
		t.Fatal(err)
	}
	if st.first == nil || st.first.code != 62 || st.second == nil || st.second.code != 37 || len(st.diffs) != 1 || len(st.conference) != 0 {
		t.Errorf("stages = %+v", st)
	}
}

func TestDayRange(t *testing.T) {
	for _, tt := range []struct{ from, to, want string }{
		{"2026-09-16", "2026-09-28", "16.–28.09.2026"},
		{"2025-07-01", "2025-10-06", "01.07.–06.10.2025"},
		{"2025-12-12", "2026-03-03", "12.12.2025–03.03.2026"},
		{"2026-11-30", "2026-11-30", "30.11.2026"},
	} {
		if got := dayRange(tt.from, tt.to); got != tt.want {
			t.Errorf("dayRange(%s, %s) = %q, want %q", tt.from, tt.to, got, tt.want)
		}
	}
}

// A repeated Schlussabstimmung of the other chamber, or one that names no
// bill on a business of several, leaves it unclear whether that chamber has
// voted on this bill: the card is not drawn rather than guess (25.059, where
// 38971 named no bill and replaced 38953).
func TestNationalratFinal_Unclear(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"d":[` +
			`{"ID":38953,"BillNumber":1,"Subject":"Vote final","MeaningYes":"Adopter le projet","VoteEnd":"/Date(1790930000000)/"},` +
			`{"ID":38954,"BillNumber":2,"Subject":"Vote final","MeaningYes":"Adopter le projet","VoteEnd":"/Date(1790930100000)/"},` +
			`{"ID":38971,"BillNumber":0,"Subject":"Vote final","MeaningYes":"Adopter le projet","VoteEnd":"/Date(1790930900000)/"}]}`))
	}))
	defer srv.Close()
	c := New(testJurisdiction)
	c.SetBaseURL(srv.URL)
	c.billCounts = map[int64]int{20250059: 2}
	_, _, err := c.nationalratFinal(20250059, billDTO{BillNumber: 1}, "2026-10-02")
	if !errors.Is(err, errUnclearFinal) {
		t.Errorf("err = %v, want the vote unclear", err)
	}
}

// The Ständerat's votes on a motion, a postulate and an initiative of the
// Wintersession 2026 get the card of their business, recorded on 12.12.2026.
func TestStaenderat_FiledCards(t *testing.T) {
	for _, tt := range []struct {
		vote, business, kind, decision, outcome string
		at                                      time.Time
		yes, no                                 string
		want                                    string
		next                                    string
	}{
		{"8763", "20253246", typeMotion, "angenommen", outcomeFailed, swiss(2026, 12, 10, 10, 9), "Antrag der Mehrheit (Ablehnung)", "Antrag der Minderheit (Annahme)", "Nationalrat | 20.03.2025 · eingereicht | 00\nBundesrat | 14.05.2025 · Antrag: Ablehnung | 00\nNationalrat | Erstrat · 15.12.2025 · angenommen | 00\nStänderat | Zweitrat · 10.12.2026 · abgelehnt | 20\n", "Erledigt"},
		{"8767", "20264121", typePostulat, "abgelehnt", outcomeFailed, swiss(2026, 12, 10, 10, 49), "Annahme des Postulats", "Ablehnung des Postulats", "Ständerat | 15.09.2026 · eingereicht | 00\nBundesrat | 25.11.2026 · Antrag: Ablehnung | 00\nStänderat | 10.12.2026 · abgelehnt | 20\n", "Erledigt"},
		{"8682", "20240419", typeParlIv, "angenommen", outcomeNoLeave, swiss(2026, 12, 3, 12, 3), "Antrag der Mehrheit (keine Folge geben)", "Antrag der Minderheit (Folge geben)", "Nationalrat | 17.04.2024 · eingereicht | 00\nKommission des Nationalrats | RK-N · 20.06.2024 · Folge gegeben | 00\nKommission des Ständerats | RK-S · 29.10.2024 · keine Folge gegeben | 00\nNationalrat | 17.09.2025 · Folge gegeben | 00\nStänderat | 03.12.2026 · keine Folge gegeben | 20\n", "Erledigt"},
	} {
		t.Run(tt.vote, func(t *testing.T) {
			c := newPathClient(t, "sr_filed")
			id, _ := strconv.ParseInt(tt.business, 10, 64)
			c.businessCodes[id] = map[string]int{typeMotion: 5, typePostulat: 6, typeParlIv: 4}[tt.kind]
			src := "sr-52-" + tt.vote
			c.labels[src] = voteLabel{meaningYes: tt.yes, meaningNo: tt.no}
			v := votes.Vote{SourceID: src, Jurisdiction: "staenderat", Date: tt.at, Decision: tt.decision, Outcome: tt.outcome,
				Affair: votes.Affair{ID: tt.business, Type: tt.kind}}
			p, err := (&Staenderat{c: c}).Process([]votes.Vote{v})
			if err != nil || p == nil {
				t.Fatalf("Process = %+v, %v", p, err)
			}
			if err := p.Validate(); err != nil {
				t.Errorf("invalid: %v", err)
			}
			t.Logf("\n%s%s %s", stepLines(p.Steps), p.StatusLabel, p.Next)
			if tt.want != "" && stepLines(p.Steps) != tt.want {
				t.Errorf("steps =\n%s\nwant\n%s", stepLines(p.Steps), tt.want)
			}
			if p.Next != tt.next {
				t.Errorf("Next = %q, want %q", p.Next, tt.next)
			}
		})
	}
}

// What a bill's type decides, as parlament.ch's data since 2023 has it: a
// Bundesbeschluss goes to the Schlussabstimmung (25.084), an einfacher
// Bundesbeschluss both chambers agree on is done (24.040), and an
// initiative's draft leaves the other chamber open.
func TestBuildPath_BillTypes(t *testing.T) {
	w, pw := pathWordsByLanguage[votes.German], processWordsByLanguage[votes.German]
	nr := &reading{council: councilNational, day: "2026-03-09", code: resolutionChangedDraft}
	agreed := &reading{council: councilStates, day: "2026-06-03", code: resolutionAgreed}
	zweitrat := pathVote{council: councilStates, adopted: true, at: swiss(2026, 6, 3, 10, 0)}

	t.Run("Bundesbeschluss", func(t *testing.T) {
		d := pathData{bill: billDTO{BillNumber: 1, BillType: billTypeDecree}, stages: billStages{first: nr}, today: agreed}
		p, err := buildPath(w, pw, d, zweitrat)
		if err != nil {
			t.Fatal(err)
		}
		if last := p.Steps[len(p.Steps)-1]; last.Label != w.finalsBoth || p.Next != pw.pendingFinal {
			t.Errorf("last step %+v, next %q: want the Schlussabstimmungen", last, p.Next)
		}
	})
	t.Run("initiative's draft, Erstrat", func(t *testing.T) {
		// It may be on the council's own rules, which it decides alone: no
		// step to come until the service records one.
		d := pathData{bill: billDTO{BillNumber: 1, BillType: billTypeLaw}, abbr: [3]string{"", "SPK-N", "SPK-S"}}
		p, err := buildPath(w, pw, d, pathVote{council: councilNational, adopted: true, at: swiss(2026, 9, 23, 10, 0), ownRules: true})
		if err != nil {
			t.Fatal(err)
		}
		if last := p.Steps[len(p.Steps)-1]; last.State == votes.StepNext || p.Next != "" {
			t.Errorf("card %s%q: want no step to come", stepLines(p.Steps), p.Next)
		}
	})
	t.Run("einfacher Bundesbeschluss beside another bill", func(t *testing.T) {
		d := pathData{bill: billDTO{BillNumber: 2, BillType: billTypeSimpleDecree}, bills: 2, stages: billStages{first: nr}, today: agreed}
		p, err := buildPath(w, pw, d, zweitrat)
		if err != nil {
			t.Fatal(err)
		}
		if p.Ended() {
			t.Errorf("card %+v: the business goes on with its other bill (23.073)", p)
		}
	})
	t.Run("einfacher Bundesbeschluss", func(t *testing.T) {
		d := pathData{bill: billDTO{BillNumber: 1, BillType: billTypeSimpleDecree}, stages: billStages{first: nr}, today: agreed}
		p, err := buildPath(w, pw, d, zweitrat)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Validate(); err != nil || !p.Ended() || p.Next != pw.done || p.StatusLabel != pw.statusHeading {
			t.Errorf("card %+v (%v): want it done on this vote", p, err)
		}
	})
}

// A council's own decision of the day tells what the vote's labels may not:
// the Nationalrat adopted 25.4556 as amended, which no rule follows; the
// Ständerat's adoption of 25.4399 was final, the Nationalrat having adopted
// the identical motion, and so was 25.4392's, though the status that day
// said otherwise; 24.3824's was not, the other council having rejected the
// identical motion. With the status recorded that day, 25.4556's card names
// where it went.
func TestFiledPath_TodaysDecision(t *testing.T) {
	for _, tt := range []struct {
		business string
		council  int
		at       time.Time
		ruleOnly bool
		want     string
	}{
		{"20254556", councilNational, swiss(2026, 9, 22, 9, 0), true,
			"Ständerat | 17.12.2025 · eingereicht | 00\nBundesrat | 11.02.2026 · Antrag: Annahme | 00\nStänderat | Erstrat · 10.03.2026 · angenommen | 00\n" +
				"Nationalrat | Zweitrat · 22.09.2026 · angenommen, mit Änderung | 11\n"},
		{"20254556", councilNational, swiss(2026, 9, 22, 9, 0), false,
			"Ständerat | 17.12.2025 · eingereicht | 00\nBundesrat | 11.02.2026 · Antrag: Annahme | 00\nStänderat | Erstrat · 10.03.2026 · angenommen | 00\n" +
				"Nationalrat | Zweitrat · 22.09.2026 · angenommen, mit Änderung | 11\nIn Kommission des Ständerats |  | 30\n"},
		{"20254392", councilNational, swiss(2025, 12, 15, 9, 0), false,
			"Nationalrat | 14.10.2025 · eingereicht | 00\nBundesrat | 26.11.2025 · Antrag: Ablehnung | 00\nNationalrat | 15.12.2025 · angenommen | 11\n" +
				"Überwiesen an den Bundesrat |  | 30\n"},
		{"20243824", councilStates, swiss(2025, 3, 19, 9, 0), true,
			"Ständerat | 03.09.2024 · eingereicht | 00\nBundesrat | 20.11.2024 · Antrag: Ablehnung | 00\nStänderat | Erstrat · 19.03.2025 · angenommen | 11\n" +
				"Kommission des Nationalrats | APK-N | 30\nNationalrat | Zweitrat | 30\n"},
		{"20254399", councilStates, swiss(2025, 12, 18, 9, 0), true,
			"Ständerat | 23.10.2025 · eingereicht | 00\nBundesrat | 26.11.2025 · Antrag: Ablehnung | 00\nStänderat | 18.12.2025 · angenommen | 11\n" +
				"Überwiesen an den Bundesrat |  | 30\n"},
	} {
		t.Run(fmt.Sprintf("%s ruleOnly=%v", tt.business, tt.ruleOnly), func(t *testing.T) {
			c := newPathClient(t, "filed_today")
			c.ruleOnly = tt.ruleOnly
			id, _ := strconv.ParseInt(tt.business, 10, 64)
			v := votes.Vote{SourceID: "x", Date: tt.at, Affair: votes.Affair{ID: tt.business, Type: typeMotion}}
			p, err := c.filedPath(id, filedVote{council: tt.council, kind: typeMotion, adopted: true, v: v})
			if err != nil || p == nil {
				t.Fatalf("filedPath = %+v, %v", p, err)
			}
			if err := p.Validate(); err != nil {
				t.Errorf("invalid: %v", err)
			}
			if got := stepLines(p.Steps); got != tt.want {
				t.Errorf("steps =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// A status that differs from the rule's next step is logged, so that the rule
// can be corrected; one that agrees is not.
func TestWithRecorded_LogsWhereTheRuleDiffers(t *testing.T) {
	var out bytes.Buffer
	latency.Out = &out
	t.Cleanup(func() { latency.Out = os.Stdout })
	for _, tt := range []struct {
		business string
		council  int
		at       time.Time
		logged   bool
	}{
		// No rule follows the amendment; the Ständerat's committee does.
		{"20254556", councilNational, swiss(2026, 9, 22, 9, 0), true},
		// The Erstrat's adoption goes to the Nationalrat's committee, as
		// the status says.
		{"20243824", councilStates, swiss(2025, 3, 19, 9, 0), false},
	} {
		out.Reset()
		c := newPathClient(t, "filed_today")
		id, _ := strconv.ParseInt(tt.business, 10, 64)
		v := votes.Vote{SourceID: "x", Date: tt.at, Affair: votes.Affair{ID: tt.business, Type: typeMotion}}
		if _, err := c.filedPath(id, filedVote{council: tt.council, kind: typeMotion, adopted: true, v: v}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "latency event=rule "); got != tt.logged {
			t.Errorf("%s: logged %v, want %v:\n%s", tt.business, got, tt.logged, out.String())
		}
	}
}

// TestBillPath_SharedStatus draws the card of 26.051's MWSTG, which the
// Nationalrat passed unamended as Zweitrat on 01.12.2026, as recorded on
// 13.12.2026. The business's status of 10.12, "In Kommission des
// Nationalrats", was the other bills' Differenzbereinigung: a card for one of
// several bills keeps the rule's step.
func TestBillPath_SharedStatus(t *testing.T) {
	c := newPathClient(t, "26051")
	v := votes.Vote{
		SourceID: "33306", Date: swiss(2026, 12, 1, 10, 42), Subtitle: "Gesamtabstimmung",
		Affair: votes.Affair{ID: "20260051", Number: "26.051", Type: typeFederalCouncil},
	}
	yes, no := 100, 92
	v.Yes, v.No, v.Decision = &yes, &no, outcomeAdopted
	c.labels[v.SourceID] = voteLabel{billNumber: 2, subject: "Gesamtabstimmung", meaningYes: "Annahme des Entwurfs", meaningNo: "Ablehnung des Entwurfs"}
	p, err := c.Process([]votes.Vote{v})
	if err != nil || p == nil {
		t.Fatalf("Process = %+v, %v", p, err)
	}
	if err := p.Validate(); err != nil {
		t.Errorf("invalid process: %v", err)
	}
	if want := "Schlussabstimmung beider Räte steht aus"; p.Next != want {
		t.Errorf("next %q, want %q\n%s", p.Next, want, stepLines(p.Steps))
	}
}

// TestStaenderat_BillProcesses draws a card per bill for the Ständerat's
// Gesamtabstimmungen on 26.041 of 08.12.2026, as recorded on 13.12.2026. The
// Nationalrat had rejected the first two bills as Erstrat on 03.12, which the
// service recorded as text without a code; the next two it had adopted.
func TestStaenderat_BillProcesses(t *testing.T) {
	c := newPathClient(t, "26041")
	s := &Staenderat{c: c}
	var group []votes.Vote
	for _, b := range []struct {
		bill int64
		id   string
		at   time.Time
		yes  int
	}{{1, "8744", swiss(2026, 12, 8, 12, 12), 42}, {4, "8748", swiss(2026, 12, 8, 12, 36), 42}} {
		yes, no := b.yes, 0
		v := votes.Vote{
			SourceID: b.id, Date: b.at, Yes: &yes, No: &no, Decision: outcomeAdopted,
			Affair: votes.Affair{ID: "20260041", Number: "26.041", Type: typeFederalCouncil},
		}
		c.labels[v.SourceID] = voteLabel{subject: "Gesamtabstimmung", billNumber: b.bill, meaningYes: "Annahme des Entwurfs", meaningNo: "Ablehnung des Entwurfs"}
		group = append(group, v)
	}
	if _, err := s.Process(group); err == nil {
		t.Fatal("Process of two bills: want NoProcess")
	}
	ps, err := s.BillProcesses(group)
	if err != nil || len(ps) != 2 || ps[0] == nil || ps[1] == nil {
		t.Fatalf("BillProcesses = %+v, %v", ps, err)
	}
	for _, p := range ps {
		if err := p.Validate(); err != nil {
			t.Errorf("invalid: %v", err)
		}
	}
	if got, want := stepLines(ps[0].Steps), "Nationalrat | Erstrat · 03.12.2026 · Ablehnung in der Gesamtabstimmung"; !strings.Contains(got, want) {
		t.Errorf("Entwurf 1 steps =\n%s\nwant a line %q", got, want)
	}
	if want := "Differenzbereinigung, zuerst in der Kommission des Nationalrats (FK-N)"; ps[0].Next != want {
		t.Errorf("Entwurf 1 next %q, want %q", ps[0].Next, want)
	}
	if got, want := stepLines(ps[1].Steps), "Nationalrat | Erstrat · 03.12.2026 · angenommen"; !strings.Contains(got, want) {
		t.Errorf("Entwurf 4 steps =\n%s\nwant a line %q", got, want)
	}
	if ps[0].Bill != "Entwurf 1 von 5" || ps[1].Bill != "Entwurf 4 von 5" {
		t.Errorf("bills %q, %q", ps[0].Bill, ps[1].Bill)
	}
}
