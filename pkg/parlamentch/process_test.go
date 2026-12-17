package parlamentch

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The process fixtures are the service's responses for six businesses,
// recorded on 09.11.2026 with only the fields the adapter reads: the German
// feed's in testdata/process, the French and Italian feeds' in its fr and it
// folders. They hold the businesses' whole histories, including what came
// after the vote each test posts, which the adapter has to leave out.
var (
	processBusiness = regexp.MustCompile(`(?:ID|BusinessNumber) eq (\d+)`)
	processBill     = regexp.MustCompile(`IdBill eq guid'([0-9a-f-]+)'`)
	processLanguage = regexp.MustCompile(`Language eq '([A-Z]{2})'`)
)

func newProcessClient(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		filter := r.URL.Query().Get("$filter")
		entity := r.URL.Path[1:]
		if entity == "Vote/$count" {
			// None of the recorded businesses has a second bill.
			_, _ = w.Write([]byte("0"))
			return
		}
		dir := filepath.Join("testdata", "process")
		if m := processLanguage.FindStringSubmatch(filter); m != nil && m[1] != "DE" {
			dir = filepath.Join(dir, strings.ToLower(m[1]))
		}
		var name string
		if entity == "Resolution" {
			m := processBill.FindStringSubmatch(filter)
			if m == nil {
				http.NotFound(w, r)
				return
			}
			matches, _ := filepath.Glob(filepath.Join(dir, "*_Resolution_"+m[1]+".json"))
			if len(matches) != 1 {
				http.NotFound(w, r)
				return
			}
			name = matches[0]
		} else {
			m := processBusiness.FindStringSubmatch(filter)
			if m == nil {
				http.NotFound(w, r)
				return
			}
			name = filepath.Join(dir, m[1]+"_"+entity+".json")
		}
		data, err := os.ReadFile(name)
		if err != nil && (entity == "Vote" || entity == "Transcript") {
			// The other chamber's Schlussabstimmung, where a test records
			// none: the service's decision stands in for it.
			_, _ = w.Write([]byte(`{"d":[]}`))
			return
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	c := New(testJurisdiction)
	c.SetBaseURL(srv.URL)
	c.retryDelay = 0
	return c
}

// processVote is a vote as the client hands it on after labelling it, with
// the meanings the service served for it.
func processVote(c *Client, sourceID, businessID, businessType, subtitle, decision, outcome, meaningYes, meaningNo string, at time.Time) votes.Vote {
	c.labels[sourceID] = voteLabel{meaningYes: meaningYes, meaningNo: meaningNo}
	return votes.Vote{
		SourceID: sourceID, Jurisdiction: "nationalrat", Body: "Nationalrat",
		Date: at, Subtitle: subtitle, Decision: decision, Outcome: outcome,
		Affair: votes.Affair{ID: businessID, Type: businessType},
	}
}

func swiss(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, zurich)
}

func TestProcess_RealBusinesses(t *testing.T) {
	c := newProcessClient(t)

	tests := []struct {
		name  string
		vote  votes.Vote
		steps []votes.ProcessStep
		next  string
	}{
		{
			// Adopted as first chamber against the Bundesrat; the Ständerat's
			// committee has since been named, and the business was still with
			// it when recorded.
			name: "motion adopted as first chamber",
			vote: processVote(c, "32084", "20243004", typeMotion, "", "angenommen", outcomeAdopted,
				"Antrag der Mehrheit (Annahme der Motion)", "Antrag der Minderheit Weichelt und des Bundesrates (Ablehnung der Motion)",
				swiss(2024, 3, 7, 12, 51)),
			steps: []votes.ProcessStep{
				{Label: "Nationalrat", Detail: "18.01.2024 · eingereicht", State: votes.StepDone},
				{Label: "Bundesrat", Detail: "21.02.2024 · Antrag: Ablehnung", State: votes.StepDone},
				{Label: "Nationalrat", Detail: "Erstrat · 07.03.2024 · angenommen", State: votes.StepCurrent, Verdict: votes.VerdictAdopted},
				{Label: "Kommission des Ständerats", Detail: "SGK-S", State: votes.StepNext},
				{Label: "Ständerat", Detail: "Zweitrat", State: votes.StepNext},
			},
			next: "Vorberatung in der Kommission des Ständerats (SGK-S)",
		},
		{
			name: "motion adopted as second chamber",
			vote: processVote(c, "36159", "20254179", typeMotion, "", "angenommen", outcomeAdopted,
				"Proposition de la majorité (adopter la motion)", "Proposition de la minorité Ryser et du Conseil fédéral (rejeter la motion)",
				swiss(2026, 6, 1, 18, 38)),
			next: "Überwiesen an den Bundesrat",
		},
		{
			name: "initiative given no leave",
			vote: processVote(c, "38790", "20250408", typeParlIv, "", "angenommen", outcomeNoLeave,
				"Proposition de la majorité (ne pas donner suite)", "Proposition de la minorité (donner suite)",
				swiss(2026, 9, 24, 17, 15)),
			next: "Erledigt",
		},
		{
			// 24.065 has two bills; the vote names its own, and the path is
			// that bill's, read off its decisions: the Nationalrat's
			// "Zustimmung" of 11.06.2026 settled the differences, and the
			// Ständerat's Schlussabstimmung of the same day, which no Vote
			// records here, is the service's decision on it. A federal law
			// adopted in both goes to the Referendumsfrist; the Bundesrat's
			// message makes room for it.
			name: "Schlussabstimmung adopted",
			vote: onBill(c, processVote(c, "36539", "20240065", typeFederalCouncil, "Vote final", "angenommen", "",
				"Adopter le projet", "Rejeter le projet", swiss(2026, 6, 19, 10, 8)), 1),
			steps: []votes.ProcessStep{
				{Label: "Nationalrat", Detail: "Erstrat · 16.09.2025 · angenommen, mit Änderungen am Entwurf", State: votes.StepDone, Verdict: votes.VerdictAdopted},
				{Label: "Ständerat", Detail: "Zweitrat · 08.06.2026 · angenommen, mit Abweichungen", State: votes.StepDone, Verdict: votes.VerdictAdopted},
				{Label: "Differenzbereinigung", Detail: "11.06.2026 · bereinigt", State: votes.StepDone},
				{Label: "Schlussabstimmung Ständerat", Detail: "19.06.2026 · angenommen", State: votes.StepDone, Verdict: votes.VerdictAdopted},
				{Label: "Schlussabstimmung Nationalrat", Detail: "19.06.2026 · angenommen", State: votes.StepCompleted},
				{Label: "Referendumsfrist", Detail: "100 Tage", State: votes.StepNext},
			},
			next: "Vom Parlament angenommen. Nächster Schritt: Referendumsfrist, 100 Tage ab Veröffentlichung im Bundesblatt",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := c.Process([]votes.Vote{tt.vote})
			if err != nil {
				t.Fatal(err)
			}
			if p == nil {
				t.Fatal("no process")
			}
			if err := p.Validate(); err != nil {
				t.Fatalf("invalid process %+v: %v", p, err)
			}
			if p.Next != tt.next {
				t.Errorf("Next = %q, want %q", p.Next, tt.next)
			}
			if tt.steps != nil && !(&votes.Process{Steps: p.Steps, Next: p.Next}).Equal(&votes.Process{Steps: tt.steps, Next: tt.next}) {
				t.Errorf("steps =\n%+v\nwant\n%+v", p.Steps, tt.steps)
			}
			for _, s := range p.Steps {
				if s.State == votes.StepDone && s.Label == "Nationalrat" && strings.HasPrefix(s.Detail, tt.vote.Date.Format("02.01.2006")) {
					t.Errorf("a decision taken on the vote's own day or later is listed as history: %+v", s)
				}
			}
		})
	}
}

// The second-chamber motion lists the Ständerat's decision before it, which
// is how the adapter knows the Nationalrat was second.
func TestProcess_SecondChamberNamesTheFirst(t *testing.T) {
	c := newProcessClient(t)
	v := processVote(c, "36159", "20254179", typeMotion, "", "angenommen", outcomeAdopted,
		"Proposition de la majorité (adopter la motion)", "Proposition de la minorité Ryser et du Conseil fédéral (rejeter la motion)",
		swiss(2026, 6, 1, 18, 38))
	p, err := c.Process([]votes.Vote{v})
	if err != nil || p == nil {
		t.Fatalf("process = %v, %v", p, err)
	}
	var sawStaenderat bool
	for _, s := range p.Steps {
		if s.Label == "Ständerat" && s.State == votes.StepDone {
			sawStaenderat = true
		}
	}
	if !sawStaenderat {
		t.Errorf("no Ständerat decision in %+v", p.Steps)
	}
}

// What has no rule gets no process, and asks the service nothing.
func TestProcess_NoRuleNoProcess(t *testing.T) {
	c := newProcessClient(t)

	cases := map[string][]votes.Vote{
		"Gesamtabstimmung whose Ja rejects the bill": {processVote(c, "c", "20260033", typeFederalCouncil, "Gesamtabstimmung", "angenommen", "",
			"Antrag der Mehrheit (Ablehnung der Vorlage)", "Antrag der Minderheit (Annahme der Vorlage)", swiss(2026, 9, 14, 18, 1))},
		"final vote whose Ja is not adopting the bill": {processVote(c, "d", "20250059", typeFederalCouncil, "Vote final", "angenommen", "",
			"Recommander de rejeter l'initiative", "Rejeter le projet", swiss(2026, 9, 14, 18, 1))},
		"amendment named only by the losing side": {processVote(c, "h", "20243732", typeMotion, "", "angenommen", outcomeAdopted,
			"Proposition de la majorité (adopter la motion)", "Proposition de la minorité (adopter la motion modifiée)", swiss(2026, 9, 24, 18, 1))},
		"adopted without amendment": {processVote(c, "i", "20243732", typeMotion, "", "angenommen", outcomeAdopted,
			"Annahme der Motion ohne Änderung", "Ablehnung der Motion", swiss(2026, 9, 24, 18, 1))},
		"no readable outcome": {processVote(c, "e", "20264001", typeMotion, "", "", "",
			"Adopter le point 1", "Rejeter le point 1", swiss(2026, 9, 14, 18, 1))},
		"unknown type": {processVote(c, "f", "20264002", "Petition", "", "angenommen", "",
			"", "", swiss(2026, 9, 14, 18, 1))},
		"no vote date": {processVote(c, "g", "20243004", typeMotion, "", "angenommen", outcomeAdopted,
			"Antrag der Mehrheit (Annahme der Motion)", "Antrag des Bundesrates (Ablehnung der Motion)", time.Time{})},
	}
	for name, group := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := c.Process(group)
			var none votes.NoProcess
			if p != nil || !errors.As(err, &none) || none.Reason == "" {
				t.Errorf("Process = %+v, %v; want no process, with a reason", p, err)
			}
		})
	}
}

// germanWords are words of the German process that a French or Italian one
// must not carry.
var germanWords = regexp.MustCompile(`Nationalrat|Ständerat|Kommission|Eingereicht|Erledigt|Antrag|Annahme|Ablehnung|Folge|Überwiesen|Bundesrat|Entwurf|Beratungen`)

// A French or Italian post gets the process the German one does, in the words
// of that language's feed and of parlament.ch's pages in it. The rules read
// the service's codes, so the businesses are the German tests' own, served
// by the French and Italian feeds, with the type codes enrich caches.
func TestProcess_FrenchAndItalian(t *testing.T) {
	type want struct {
		steps  []string // "state label | detail"
		next   string
		status string
		about  string
	}
	vote := func(c *Client, id string) votes.Vote {
		switch id {
		case "20243004":
			return processVote(c, "32084", id, "", "", "angenommen", outcomeAdopted,
				"Antrag der Mehrheit (Annahme der Motion)", "Antrag der Minderheit Weichelt und des Bundesrates (Ablehnung der Motion)", swiss(2024, 3, 7, 12, 51))
		case "20254179":
			return processVote(c, "36159", id, "", "", "angenommen", outcomeAdopted,
				"Proposition de la majorité (adopter la motion)", "Proposition de la minorité Ryser et du Conseil fédéral (rejeter la motion)", swiss(2026, 6, 1, 18, 38))
		case "20200454":
			return processVote(c, "x", id, "", "", "angenommen", outcomeNoLeave,
				"Antrag der Minderheit (keine Folge geben)", "Antrag der Mehrheit (Folge geben)", swiss(2023, 2, 27, 18, 44))
		case "20250301":
			return processVote(c, "35999", id, "", "", "", "", "", "", swiss(2026, 4, 28, 9, 21))
		}
		t.Fatalf("no vote for %s", id)
		return votes.Vote{}
	}
	codes := map[int64]int{20243004: 5, 20254179: 5, 20200454: 4, 20250301: 3, 20240065: 1}

	tests := []struct {
		lang     votes.Language
		business string
		subtitle string // a final vote's, as the post labels it
		want     want
	}{
		{votes.French, "20243004", "", want{
			steps: []string{
				"0 Conseil national | 18.01.2024 · dépôt",
				"0 Conseil fédéral | 21.02.2024 · Proposition: Rejet",
				"1 Conseil national | Premier conseil · 07.03.2024 · adoptée",
				"3 Commission du Conseil des Etats | CSSS-E",
				"3 Conseil des Etats | Second conseil",
			},
			next:  "Examen préalable par la commission du Conseil des Etats (CSSS-E)",
			about: "La motion charge le Conseil fédéral de déposer un projet d’acte de l’Assemblée fédérale ou de prendre une mesure.",
		}},
		{votes.Italian, "20243004", "", want{
			steps: []string{
				"0 Consiglio nazionale | 18.01.2024 · deposito",
				"0 Consiglio federale | 21.02.2024 · Proposta: Respingere",
				"1 Consiglio nazionale | Camera prioritaria · 07.03.2024 · accolta",
				"3 Commissione del Consiglio degli Stati | CSSS-S",
				"3 Consiglio degli Stati | Seconda Camera",
			},
			next:  "Esame preliminare nella commissione del Consiglio degli Stati (CSSS-S)",
			about: "La mozione incarica il Consiglio federale di presentare un disegno di atto legislativo dell’Assemblea federale o di prendere un provvedimento.", //nolint:misspell // Italian, as parlament.ch words it
		}},
		{votes.French, "20254179", "", want{next: "Transmis au Conseil fédéral"}},
		{votes.Italian, "20254179", "", want{next: "Trasmesso al Consiglio federale"}},
		{votes.French, "20200454", "", want{
			steps: []string{
				"0 Conseil national | 19.06.2020 · dépôt",
				"0 Commission du Conseil national | CSEC-N · 01.07.2021 · donné suite",
				"0 Commission du Conseil des Etats | CSEC-E · 16.11.2021 · pas donné suite",
				"2 Conseil national | 27.02.2023 · pas donné suite",
			},
			next: "Liquidé", status: "Etat des délibérations:",
		}},
		{votes.Italian, "20200454", "", want{
			steps: []string{
				"0 Consiglio nazionale | 19.06.2020 · deposito",
				"0 Commissione del Consiglio nazionale | CSEC-N · 01.07.2021 · dato seguito",
				"0 Commissione del Consiglio degli Stati | CSEC-S · 16.11.2021 · non dato seguito",
				"2 Consiglio nazionale | 27.02.2023 · non dato seguito",
			},
			next: "Liquidato", status: "Stato delle deliberazioni:",
		}},
		{votes.Italian, "20250301", "", want{
			steps: []string{
				"0 Depositato | 28.01.2025",
				"0 Consiglio degli Stati | 16.06.2025 · non dato seguito",
				"2 Consiglio nazionale | 28.04.2026 · non dato seguito",
			},
			next: "Liquidato", status: "Stato delle deliberazioni:",
			about: "Ogni Cantone può proporre mediante un’iniziativa che una commissione elabori un progetto di atto legislativo dell'Assemblea federale.", //nolint:misspell // Italian, as parlament.ch words it
		}},
		{votes.French, "20240065", "Vote final", want{
			steps: []string{
				"0 Conseil national | Premier conseil · 16.09.2025 · adopté, avec modifications du projet",
				"0 Conseil des Etats | Second conseil · 08.06.2026 · adopté, avec divergences",
				"0 Elimination des divergences | 11.06.2026 · éliminées",
				"0 Vote final au Conseil des Etats | 19.06.2026 · adopté",
				"4 Vote final au Conseil national | 19.06.2026 · adopté",
				"3 Délai référendaire | 100 jours",
			},
			next:   "Adopté par le Parlement. Prochaine étape: délai référendaire de 100 jours dès la publication dans la Feuille fédérale",
			status: "Etat des délibérations:",
		}},
		{votes.Italian, "20240065", "Votazione finale", want{
			steps: []string{
				"0 Consiglio nazionale | Camera prioritaria · 16.09.2025 · approvato, con modifiche al disegno",
				"0 Consiglio degli Stati | Seconda Camera · 08.06.2026 · approvato, con divergenze",
				"0 Appianamento delle divergenze | 11.06.2026 · appianate",
				"0 Votazione finale Consiglio degli Stati | 19.06.2026 · approvato",
				"4 Votazione finale Consiglio nazionale | 19.06.2026 · approvato",
				"3 Termine di referendum | 100 giorni",
			},
			next:   "Approvato dal Parlamento. Prossima tappa: termine di referendum di 100 giorni dalla pubblicazione nel Foglio federale",
			status: "Stato delle deliberazioni:",
		}},
	}
	for _, tt := range tests {
		t.Run(string(tt.lang)+" "+tt.business, func(t *testing.T) {
			c := newProcessClient(t)
			c.jurisdiction.Language = tt.lang
			for id, code := range codes {
				c.businessCodes[id] = code
			}
			var v votes.Vote
			if tt.subtitle != "" {
				v = onBill(c, processVote(c, "36539", tt.business, "", tt.subtitle, "angenommen", "",
					"Adopter le projet", "Rejeter le projet", swiss(2026, 6, 19, 10, 8)), 1)
			} else {
				v = vote(c, tt.business)
			}
			p, err := c.Process([]votes.Vote{v})
			if err != nil || p == nil {
				t.Fatalf("Process = %+v, %v", p, err)
			}
			if err := p.Validate(); err != nil {
				t.Fatalf("invalid process %+v: %v", p, err)
			}
			var got []string
			for _, s := range p.Steps {
				got = append(got, strconv.Itoa(int(s.State))+" "+s.Label+" | "+s.Detail)
				if germanWords.MatchString(s.Label + " " + s.Detail) {
					t.Errorf("German in step %+v", s)
				}
			}
			if tt.want.steps != nil && strings.Join(got, "\n") != strings.Join(tt.want.steps, "\n") {
				t.Errorf("steps =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want.steps, "\n"))
			}
			if p.Next != tt.want.next || p.StatusLabel != tt.want.status {
				t.Errorf("status %q next %q, want %q %q", p.StatusLabel, p.Next, tt.want.status, tt.want.next)
			}
			if tt.want.about != "" && p.About != tt.want.about {
				t.Errorf("About = %q, want %q", p.About, tt.want.about)
			}
			if germanWords.MatchString(p.Next + " " + p.StatusLabel + " " + p.Bill + " " + p.About) {
				t.Errorf("German in %+v", p)
			}
		})
	}
}

// onBill records which bill a vote was on, as the listing serves it.
func onBill(c *Client, v votes.Vote, bill int64) votes.Vote {
	l := c.labels[v.SourceID]
	l.billNumber = bill
	c.labels[v.SourceID] = l
	return v
}

// A business with several bills gets no process where the vote does not say
// which it was on: its decisions are filed per bill, and a card merging them
// read as one bill rejected and then adopted. 24.065 has two bills.
func TestProcess_SeveralBillsNoProcess(t *testing.T) {
	c := newProcessClient(t)
	v := processVote(c, "36539", "20240065", typeFederalCouncil, "Vote final", "angenommen", "",
		"Adopter le projet", "Rejeter le projet", swiss(2026, 6, 19, 10, 8))
	var none votes.NoProcess
	if p, err := c.Process([]votes.Vote{v}); p != nil || !errors.As(err, &none) {
		t.Errorf("Process = %+v, %v; want no process, with a reason", p, err)
	}
}

// A vote whose meanings the service does not serve takes the decision it
// records for the Nationalrat that day, once it has: 25.301, recorded here
// after the decision was.
func TestProcess_RecordedOutcome(t *testing.T) {
	c := newProcessClient(t)
	v := processVote(c, "35999", "20250301", typeStandesIv, "", "", "", "", "", swiss(2026, 4, 28, 9, 21))
	p, err := c.Process([]votes.Vote{v})
	if err != nil || p == nil {
		t.Fatalf("Process = %+v, %v", p, err)
	}
	last := p.Steps[len(p.Steps)-1]
	want := votes.ProcessStep{Label: "Nationalrat", Detail: "28.04.2026 · keine Folge gegeben", State: votes.StepEnded}
	if last != want {
		t.Errorf("this vote's step = %+v, want %+v", last, want)
	}
	if p.Next != "Erledigt" || p.StatusLabel != "Stand der Beratungen:" {
		t.Errorf("status = %q %q", p.StatusLabel, p.Next)
	}
	if p.About != typeAbout[votes.German][typeStandesIv] {
		t.Errorf("About = %q", p.About)
	}
}

// The committees' decisions on an initiative are steps of its history, as the
// business page lists them, labelled by the committee: 20.454.
func TestProcess_CommitteeDecisions(t *testing.T) {
	c := newProcessClient(t)
	v := processVote(c, "x", "20200454", typeParlIv, "", "angenommen", outcomeNoLeave,
		"Antrag der Minderheit (keine Folge geben)", "Antrag der Mehrheit (Folge geben)", swiss(2023, 2, 27, 18, 44))
	p, err := c.Process([]votes.Vote{v})
	if err != nil || p == nil {
		t.Fatalf("Process = %+v, %v", p, err)
	}
	var got []string
	for _, s := range p.Steps {
		got = append(got, s.Label+" | "+s.Detail)
	}
	want := []string{
		"Nationalrat | 19.06.2020 · eingereicht",
		"Kommission des Nationalrats | WBK-N · 01.07.2021 · Folge gegeben",
		"Kommission des Ständerats | WBK-S · 16.11.2021 · keine Folge gegeben",
		"Nationalrat | 27.02.2023 · keine Folge gegeben",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("steps =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A vote after which the business goes on under a status that is not certain
// gets the path up to it and no next step; after an adopted Gesamtabstimmung
// on a law, the line that its Schlussabstimmung is still ahead.
func TestProcess_OpenEnded(t *testing.T) {
	c := newProcessClient(t)
	bill := func(v votes.Vote, n int64) votes.Vote {
		l := c.labels[v.SourceID]
		l.billNumber = n
		c.labels[v.SourceID] = l
		return v
	}
	at := func(ms int64) time.Time { return parseODataDate(fmt.Sprintf("/Date(%d)/", ms)) }

	tests := []struct {
		name       string
		vote       votes.Vote
		step       string
		label      string
		next       string
		voteAbout  string
		verdict    votes.StepVerdict
		afterSteps int
	}{
		{
			// Keine Abgangsentschädigungen ans Topkader: its Schlussabstimmung
			// followed the next day, and is history the card must not show.
			// The Nationalrat agreed as Zweitrat; the Schlussabstimmungen are
			// certain to come, whatever is recorded later.
			name: "law adopted in the Gesamtabstimmung",
			vote: bill(processVote(c, "38927", "20230432", typeParlIv, "Vote sur l'ensemble", "angenommen", "",
				"Adopter le projet", "Rejeter le projet", at(1790853286360)), 1),
			step: "Zweitrat · 01.10.2026 · Gesamtabstimmung: angenommen, ohne Abweichungen", label: "Noch nicht endgültig:", next: "Schlussabstimmung beider Räte steht aus",
			voteAbout: "Die Erstberatung eines Erlassentwurfes endet mit der Gesamtabstimmung.",
			verdict:   votes.VerdictAdopted,
		},
		{
			// The Tabakproduktegesetz went on: the Ständerat held to it, and
			// the Nationalrat adopted it a year later.
			name: "law rejected in the Gesamtabstimmung",
			vote: bill(processVote(c, "31954", "20230049", typeFederalCouncil, "Gesamtabstimmung", "abgelehnt", "",
				"Annahme der Vorlage", "Ablehnung der Vorlage", at(1709202687375)), 1),
			step:      "Zweitrat · 29.02.2024 · Gesamtabstimmung: abgelehnt",
			voteAbout: "Die Erstberatung eines Erlassentwurfes endet mit der Gesamtabstimmung.",
			verdict:   votes.VerdictRejected,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := c.Process([]votes.Vote{tt.vote})
			if err != nil || p == nil {
				t.Fatalf("Process = %+v, %v", p, err)
			}
			if err := p.Validate(); err != nil {
				t.Fatalf("invalid process %+v: %v", p, err)
			}
			last := p.Steps[len(p.Steps)-1]
			if last.State == votes.StepNext {
				last = p.Steps[len(p.Steps)-2]
			} else if !p.Open() {
				t.Errorf("process is not open: %+v", p.Steps)
			}
			if last.Label != "Nationalrat" || last.Detail != tt.step || last.State != votes.StepCurrent {
				t.Errorf("last step = %+v, want Nationalrat %q, this vote's", last, tt.step)
			}
			// The business goes on either way, so the verdict is what keeps
			// a rejected bill's step from being drawn with a tick.
			if last.Verdict != tt.verdict {
				t.Errorf("verdict = %d, want %d", last.Verdict, tt.verdict)
			}
			if p.StatusLabel != tt.label || p.Next != tt.next {
				t.Errorf("line = %q %q, want %q %q", p.StatusLabel, p.Next, tt.label, tt.next)
			}
			if p.VoteAbout != tt.voteAbout {
				t.Errorf("VoteAbout = %q, want %q", p.VoteAbout, tt.voteAbout)
			}
			for _, s := range p.Steps {
				if s.State == votes.StepCurrent || s.State == votes.StepNext {
					break
				}
				if s.State != votes.StepDone && s.State != votes.StepSkipped {
					t.Errorf("history step %+v is not a step taken", s)
				}
				if s.Label == "Nationalrat" && strings.HasPrefix(s.Detail, tt.vote.Date.Format("02.01.2006")) {
					t.Errorf("the Nationalrat's decision of the vote's day is listed as history: %+v", s)
				}
			}
		})
	}
}

// A Schlussabstimmung's status card says what one is.
func TestProcess_FinalVoteSaysWhatItIs(t *testing.T) {
	c := newProcessClient(t)
	v := processVote(c, "38948", "20230432", typeParlIv, "Vote final", "angenommen", "",
		"Adopter le projet", "Rejeter le projet", parseODataDate("/Date(1790933072759)/"))
	l := c.labels["38948"]
	l.billNumber = 1
	c.labels["38948"] = l
	p, err := c.Process([]votes.Vote{v})
	if err != nil || p == nil || !p.Ended() {
		t.Fatalf("Process = %+v, %v; want the business closed", p, err)
	}
	if !strings.HasSuffix(p.VoteAbout, "ist er als Erlass der Bundesversammlung gültig zu Stande gekommen.") {
		t.Errorf("VoteAbout = %q, want the Parlamentswörterbuch on the Schlussabstimmung", p.VoteAbout)
	}
}

// The French and Italian posts word the open process in their own language.
func TestProcess_OpenEndedInFrenchAndItalian(t *testing.T) {
	for _, tt := range []struct {
		lang                        votes.Language
		subtitle, step, label, next string
	}{
		{votes.French, "Vote sur l'ensemble", "Second conseil · 01.10.2026 · Vote sur l’ensemble: adopté, sans divergences", "Pas encore définitif:", "vote final des deux conseils encore à venir"},
		{votes.Italian, "Votazione sul complesso", "Seconda Camera · 01.10.2026 · Votazione sul complesso: approvato, senza divergenze", "Non ancora definitivo:", "votazione finale delle due Camere ancora da svolgere"}, //nolint:misspell // Italian
	} {
		t.Run(string(tt.lang), func(t *testing.T) {
			c := newProcessClient(t)
			c.jurisdiction.Language = tt.lang
			c.businessCodes[20230432] = 4
			v := onBill(c, processVote(c, "38927", "20230432", "", tt.subtitle, "angenommen", "",
				"Adopter le projet", "Rejeter le projet", parseODataDate("/Date(1790853286360)/")), 1)
			p, err := c.Process([]votes.Vote{v})
			if err != nil || p == nil || p.Validate() != nil {
				t.Fatalf("Process = %+v, %v", p, err)
			}
			if last := p.Steps[len(p.Steps)-2]; last.Detail != tt.step {
				t.Errorf("this vote's step = %q, want %q", last.Detail, tt.step)
			}
			if p.StatusLabel != tt.label || p.Next != tt.next {
				t.Errorf("line = %q %q, want %q %q", p.StatusLabel, p.Next, tt.label, tt.next)
			}
			if germanWords.MatchString(p.StatusLabel + p.Next + p.VoteAbout + p.Steps[len(p.Steps)-2].Detail + p.Steps[len(p.Steps)-1].Label) {
				t.Errorf("German in %+v", p)
			}
		})
	}
}

// voranschlagVotes are the Voranschlag 2027's four Gesamtabstimmungen of
// 03.12.2026, filed on business.
func voranschlagVotes(c *Client, business string) []votes.Vote {
	var g []votes.Vote
	for _, v := range []struct {
		id                string
		bill              int64
		decision, yes, no string
		ms                int64
	}{
		{"39162", 1, "abgelehnt", "Antrag der Mehrheit (Ablehnung der Vorlage)", "Antrag der Minderheit Kaufmann (Annahme der Vorlage)", 1796318055000},
		{"39163", 2, "abgelehnt", "Annahme der Vorlage", "Ablehnung der Vorlage", 1796318336329},
		{"39164", 4, "angenommen", "Annahme der Vorlage", "Ablehnung der Vorlage", 1796318431012},
		{"39165", 5, "angenommen", "Annahme der Vorlage", "Ablehnung der Vorlage", 1796318492025},
	} {
		g = append(g, onBill(c, processVote(c, v.id, business, typeFederalCouncil, "Gesamtabstimmung", v.decision, "",
			v.yes, v.no, parseODataDate(fmt.Sprintf("/Date(%d)/", v.ms))), v.bill))
	}
	return g
}

// The Voranschlag 2027's four Gesamtabstimmungen of 03.12.2026, one per bill,
// posted as one group: two bills rejected, two adopted. Every bill had come
// the same way, so the card shows that path once, and this vote's step names
// the votes rather than a verdict, and claims none: no tick, no cross. The
// Ständerat had decided on none of them, so its committee and it are next,
// for the rejected bills as for the adopted.
func TestProcess_GesamtabstimmungenOnSeveralBills(t *testing.T) {
	c := newProcessClient(t)
	p, err := c.Process(voranschlagVotes(c, "20260041"))
	if err != nil || p == nil || p.Validate() != nil {
		t.Fatalf("Process = %+v, %v", p, err)
	}
	if step := p.Steps[len(p.Steps)-3]; step.Detail != "03.12.2026 · Gesamtabstimmungen über 4 Entwürfe" || step.State != votes.StepCurrent || step.Verdict != votes.VerdictNone {
		t.Errorf("this vote's step = %+v", step)
	}
	if committee, council := p.Steps[len(p.Steps)-2], p.Steps[len(p.Steps)-1]; committee.Label != "Kommission des Ständerats" || committee.Detail != "FK-S" ||
		council.Label != "Ständerat" || council.Detail != "Zweitrat" || council.State != votes.StepNext {
		t.Errorf("next steps = %+v, %+v, want the FK-S and the Ständerat", committee, council)
	}
	if p.StatusLabel != "" || p.Next != "Vorberatung in der Kommission des Ständerats (FK-S)" {
		t.Errorf("line = %q %q, want the FK-S", p.StatusLabel, p.Next)
	}
	if p.Bill != "" {
		t.Errorf("Bill = %q, want none for votes on four bills", p.Bill)
	}
	if p.VoteAbout == "" {
		t.Error("no sentence on the Gesamtabstimmung")
	}

}

// The same votes, where one bill had a decision the others did not: the
// service's history is per bill, and one card cannot show four. This business
// is the recording of 26.041 with that decision added.
func TestBillProcesses_Voranschlag(t *testing.T) {
	c := newProcessClient(t)
	g := voranschlagVotes(c, "29990041")
	_, err := c.Process(g)
	var none votes.NoProcess
	if !errors.As(err, &none) {
		t.Errorf("Process error = %v, want no process for bills that came different ways", err)
	}

	// Each vote then gets its own bill's process, as a vote on that bill
	// alone would.
	ps, err := c.BillProcesses(g)
	if err != nil || len(ps) != len(g) {
		t.Fatalf("BillProcesses = %d processes, %v; want %d", len(ps), err, len(g))
	}
	// Ja on bill 1 meant rejecting it: no rule, so no card for it.
	if ps[0] != nil {
		t.Errorf("bill 1, Ja meaning rejection: process %+v, want none", ps[0])
	}
	for i, want := range map[int]string{1: "Entwurf 2 von", 2: "Entwurf 4 von", 3: "Entwurf 5 von"} {
		p := ps[i]
		if p == nil || p.Validate() != nil {
			t.Fatalf("vote %d: process %+v", i+1, p)
		}
		if !strings.HasPrefix(p.Bill, want) {
			t.Errorf("vote %d: Bill = %q, want %q…", i+1, p.Bill, want)
		}
		// Bills 4 and 5 go to the Ständerat's committee. Bill 2 is the one
		// with the decision the others lack, the Ständerat's: the Nationalrat
		// decided it second, and what follows is not certain.
		const toStates = "Vorberatung in der Kommission des Ständerats (FK-S)"
		if want := map[int]string{1: "", 2: toStates, 3: toStates}[i]; p.Next != want {
			t.Errorf("vote %d: Next = %q, want %q", i+1, p.Next, want)
		}
	}
	if ps[1].Equal(ps[2]) {
		t.Error("bills 2 and 4 have the same process, want each its own")
	}

	// A group with a vote that is no Schluss- or Gesamtabstimmung has no one
	// bill per vote to follow.
	mixed := append([]votes.Vote{}, g...)
	mixed[1].Subtitle = "Detailberatung"
	if _, err := c.BillProcesses(mixed); !errors.As(err, &none) {
		t.Errorf("BillProcesses with a Detailberatung: %v, want no process", err)
	}
	// A vote that names no bill gets no process; the others keep theirs.
	unnamed := append([]votes.Vote{}, g...)
	unnamed[2] = onBill(c, unnamed[2], 0)
	if ps, err := c.BillProcesses(unnamed); err != nil || ps[2] != nil || ps[1] == nil || ps[3] == nil {
		t.Errorf("BillProcesses with a vote on no bill: %v, %v", ps, err)
	}
	// A vote a repetition replaced gets none, and its bill is the
	// repetition's: two votes on bill 4, the first replaced, are not two on
	// one bill.
	l := c.labels[g[2].SourceID]
	l.repeated = true
	c.labels[g[2].SourceID] = l
	again := append([]votes.Vote{}, g...)
	again[3] = onBill(c, again[3], 4)
	if ps, err := c.BillProcesses(again); err != nil || ps[2] != nil || ps[3] == nil || !strings.HasPrefix(ps[3].Bill, "Entwurf 4 von") {
		t.Errorf("BillProcesses with a repeated vote: %v, %v", ps, err)
	}
	l.repeated = false
	c.labels[g[2].SourceID] = l

	// A group with two votes on the same bill gets none at all.
	twice := append([]votes.Vote{}, g[1], g[1])
	if _, err := c.BillProcesses(twice); !errors.As(err, &none) {
		t.Errorf("BillProcesses on one bill twice: %v, want no process", err)
	}
}

// Where the service has recorded where the business went after the vote, the
// card names it: the first status timed after the vote. Without one, as at
// posting time for 23.432 (no status history recorded here), it ends at the
// vote.
func TestProcess_OpenEndedNamesTheRecordedNextStep(t *testing.T) {
	c := newProcessClient(t)
	at := func(ms int64) time.Time { return parseODataDate(fmt.Sprintf("/Date(%d)/", ms)) }
	tests := []struct {
		name   string
		vote   votes.Vote
		next   string
		status string
		closed votes.StepState
		// lastLabel is the last step's label where it is not next's.
		lastLabel string
	}{
		// The Ständerat's committee had refused leave; the Nationalrat gave
		// it, and the committee examines it again before the Ständerat
		// decides, as the status recorded since says.
		{name: "initiative given leave", next: "Vorprüfung in der Kommission des Ständerats (WBK-S)", lastLabel: "Ständerat",
			vote: processVote(c, "38787", "20260404", typeParlIv, "", "angenommen", outcomeLeave,
				"Proposition de la majorité (donner suite)", "Proposition de la minorité (ne pas donner suite)", at(1790189649837))},
		{name: "motion adopted as amended", next: "Überwiesen an den Bundesrat",
			vote: processVote(c, "38799", "20243732", typeMotion, "", "angenommen", outcomeAdopted,
				"Proposition de la majorité (adopter la motion modifiée)", "Proposition de la minorité Källin et du Conseil fédéral (rejeter la motion)", at(1790241324310))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := c.Process([]votes.Vote{tt.vote})
			if err != nil || p == nil || p.Validate() != nil {
				t.Fatalf("Process = %+v, %v", p, err)
			}
			if p.Next != tt.next || p.StatusLabel != tt.status {
				t.Errorf("next = %q %q, want %q %q", p.StatusLabel, p.Next, tt.status, tt.next)
			}
			last := p.Steps[len(p.Steps)-1]
			if tt.closed != 0 {
				if last.State != tt.closed || !p.Ended() {
					t.Errorf("last step %+v, want this vote's, closing the business", last)
				}
			} else if want := map[bool]string{true: tt.lastLabel, false: tt.next}[tt.lastLabel != ""]; last.State != votes.StepNext || last.Label != want {
				t.Errorf("last step %+v, want the recorded status to come", last)
			}
		})
	}
}

// A decree's Ja adopts it whatever the note on its content says; a motion's Ja
// does not, even where the motion is to adopt.
func TestAdoptsBill(t *testing.T) {
	for meaning, want := range map[string]bool{
		"Annahme der Vorlage": true,
		"Adopter le projet (recommandation de rejeter l'initiative)":         true, //nolint:misspell // French, as the service serves it
		"Annahme der Vorlage (Empfehlung auf Ablehnung der Volksinitiative)": true,
		"Antrag der Mehrheit (Annahme der Vorlage)":                          false,
		"Antrag der Mehrheit (Ablehnung der Vorlage)":                        false,
		"Annahme der Vorlage (unclosed":                                      false,
		"":                                                                   false,
	} {
		if got := adoptsBill(meaning); got != want {
			t.Errorf("adoptsBill(%q) = %v, want %v", meaning, got, want)
		}
	}
}
