package testfixtures

import (
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The four posts on 25.058 (LSVA) as #202 benchmarks them: one business, seen
// by the status card from each of its four decisive votes. The tallies and
// Fraktion counts are the real ones; the steps are the benchmark's, the target
// the status card's builder is held to. They show the business, not the
// posting chamber: committees as steps of their own, every step certain to
// follow drawn dashed, the other chamber's Schlussabstimmung as the step after
// the first, and the Referendumsfrist after both.

const (
	lsvaTitle     = "Leistungsabhängige Schwerverkehrsabgabe LSVA. Weiterentwicklung. Teilrevision SVAG"
	lsvaAffairURL = "https://www.parlament.ch/de/ratsbetrieb/suche-curia-vista/geschaeft?AffairId=20250058"
	lsvaOverall   = "Die Erstberatung eines Erlassentwurfes endet mit der Gesamtabstimmung."
	lsvaFinal     = "Stimmen beide Räte einem Erlassentwurf in der Schlussabstimmung zu, ist er als Erlass der Bundesversammlung gültig zu Stande gekommen."
)

// fraktionCount is one Fraktion's row. The Nationalrat's chair does not vote
// and is in no row, as the post leaves the chair out.
type fraktionCount = struct {
	Name                string
	Ja, Nein, Enth, Abw int
}

func lsvaVote(jurisdiction, body, number, archive, subtitle string, at time.Time, ja, nein, enth, abw int, f []fraktionCount) votes.Vote {
	return votes.Vote{
		SourceID:     number,
		Jurisdiction: jurisdiction,
		Body:         body,
		Number:       number,
		Date:         at,
		Title:        lsvaTitle,
		Subtitle:     subtitle,
		Type:         "Normal",
		Decision:     "angenommen",
		Outcome:      "angenommen",
		Yes:          intPtr(ja),
		No:           intPtr(nein),
		Abstention:   intPtr(enth),
		Absent:       intPtr(abw),
		SourceURL:    lsvaAffairURL,
		GroupURL:     lsvaAffairURL,
		ArchiveURL:   archive,
		Attribution:  "Daten: Parlamentsdienste der Bundesversammlung, Bern",
		MemberVotes:  makeStimmabgaben(f),
		Affair: votes.Affair{
			Number: "25.058",
			Title:  lsvaTitle,
			ID:     "20250058",
			URL:    lsvaAffairURL,
			Type:   "Geschäft des Bundesrates",
		},
	}
}

var zurich = func() *time.Location {
	l, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err)
	}
	return l
}()

// LSVANationalratGesamt is the Nationalrat's Gesamtabstimmung as Erstrat,
// 09.03.2026: benchmark slide 1.
func LSVANationalratGesamt() []votes.Vote {
	v := lsvaVote("nationalrat", "Nationalrat", "31958",
		"https://www.parlament.ch/poly/Abstimmung/52/out/vote_52_31958.pdf", "Gesamtabstimmung",
		time.Date(2026, 3, 9, 21, 37, 48, 0, zurich), 131, 60, 0, 7, []fraktionCount{
			{"SVP", 63, 0, 0, 2}, {"SP", 0, 38, 0, 3}, {"Mitte-EVP", 31, 0, 0, 0},
			{"FDP", 26, 0, 0, 1}, {"Grüne", 0, 22, 0, 1}, {"GLP", 11, 0, 0, 0},
		})
	return withProcess([]votes.Vote{v}, votes.Process{
		Steps: []votes.ProcessStep{
			{Label: "Bundesrat", Detail: "28.05.2025 · Botschaft", State: votes.StepDone},
			{Label: "Kommission des Nationalrats", Detail: "KVF-N · Vorberatung 01.07.–06.10.2025", State: votes.StepDone},
			{Label: "Nationalrat", Detail: "Erstrat · 09.03.2026 · Gesamtabstimmung: angenommen", State: votes.StepCurrent, Verdict: votes.VerdictAdopted},
			{Label: "Kommission des Ständerats", Detail: "KVF-S", State: votes.StepNext},
			{Label: "Ständerat", Detail: "Zweitrat", State: votes.StepNext},
			{Label: "Schlussabstimmungen beider Räte", State: votes.StepNext},
		},
		Next:      "Vorberatung in der Kommission des Ständerats (KVF-S)",
		VoteAbout: lsvaOverall,
	})
}

// LSVAStaenderatGesamt is the Ständerat's Gesamtabstimmung as Zweitrat,
// 03.06.2026: benchmark slide 2.
func LSVAStaenderatGesamt() []votes.Vote {
	v := lsvaVote("staenderat", "Ständerat", "8253",
		"https://www.parlament.ch/poly/AbstimmungSR/52/out/Abstimmung_52_8253.pdf", "Gesamtabstimmung",
		time.Date(2026, 6, 3, 10, 0, 24, 0, zurich), 35, 8, 0, 2, []fraktionCount{
			{"Mitte-EVP", 14, 0, 0, 0}, {"FDP", 10, 0, 0, 2}, {"SVP", 7, 0, 0, 0},
			{"SP", 0, 7, 0, 0}, {"Grüne", 2, 1, 0, 0}, {"GLP", 1, 0, 0, 0}, {"Fraktionslos", 1, 0, 0, 0},
		})
	return withProcess([]votes.Vote{v}, votes.Process{
		Steps: []votes.ProcessStep{
			{Label: "Bundesrat", Detail: "28.05.2025 · Botschaft", State: votes.StepDone},
			{Label: "Nationalrat", Detail: "Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Kommission des Ständerats", Detail: "KVF-S · Vorberatung", State: votes.StepDone},
			{Label: "Ständerat", Detail: "Zweitrat · 03.06.2026 · Gesamtabstimmung: angenommen, mit Abweichungen", State: votes.StepCurrent, Verdict: votes.VerdictAdopted},
			{Label: "Differenzbereinigung", Detail: "zuerst Kommission des Nationalrats (KVF-N)", State: votes.StepNext},
			{Label: "Schlussabstimmungen beider Räte", State: votes.StepNext},
		},
		Next:      "Differenzbereinigung, zuerst in der Kommission des Nationalrats (KVF-N)",
		VoteAbout: lsvaOverall,
	})
}

// LSVAStaenderatSchluss is the Ständerat's Schlussabstimmung, 02.10.2026
// 08:21, the first of the two: benchmark slide 3. The business is not
// "Erledigt" yet; the Nationalrat's final vote comes next.
func LSVAStaenderatSchluss() []votes.Vote {
	v := lsvaVote("staenderat", "Ständerat", "8618",
		"https://www.parlament.ch/poly/AbstimmungSR/52/out/Abstimmung_52_8618.pdf", "Schlussabstimmung",
		time.Date(2026, 10, 2, 8, 21, 35, 0, zurich), 37, 0, 8, 0, []fraktionCount{
			{"Mitte-EVP", 14, 0, 0, 0}, {"FDP", 12, 0, 0, 0}, {"SVP", 7, 0, 0, 0},
			{"SP", 1, 0, 6, 0}, {"Grüne", 1, 0, 2, 0}, {"GLP", 1, 0, 0, 0}, {"Fraktionslos", 1, 0, 0, 0},
		})
	return withProcess([]votes.Vote{v}, votes.Process{
		Steps: []votes.ProcessStep{
			{Label: "Nationalrat", Detail: "Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Ständerat", Detail: "Zweitrat · 03.06.2026 · angenommen, mit Abweichungen", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Differenzbereinigung", Detail: "16.–28.09.2026 · je zwei Runden pro Rat", State: votes.StepDone},
			{Label: "Einigungskonferenz", Detail: "30.09.2026 · Antrag von beiden Räten angenommen", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Schlussabstimmung Ständerat", Detail: "02.10.2026 · angenommen, 37:0", State: votes.StepCurrent, Verdict: votes.VerdictAdopted},
			{Label: "Schlussabstimmung Nationalrat", Detail: "02.10.2026", State: votes.StepNext},
		},
		Next:      "Schlussabstimmung im Nationalrat",
		VoteAbout: lsvaFinal,
	})
}

// LSVANationalratSchluss is the Nationalrat's Schlussabstimmung, 02.10.2026
// 09:28, the second: benchmark slide 4. Parliament is done; the
// Referendumsfrist follows.
func LSVANationalratSchluss() []votes.Vote {
	v := lsvaVote("nationalrat", "Nationalrat", "33214",
		"https://www.parlament.ch/poly/Abstimmung/52/out/vote_52_33214.pdf", "Schlussabstimmung",
		time.Date(2026, 10, 2, 9, 28, 17, 0, zurich), 133, 24, 39, 3, []fraktionCount{
			{"SVP", 66, 0, 0, 0}, {"SP", 0, 2, 39, 0}, {"Mitte-EVP", 30, 0, 0, 1},
			{"FDP", 27, 0, 0, 0}, {"Grüne", 0, 22, 0, 1}, {"GLP", 10, 0, 0, 1},
		})
	return withProcess([]votes.Vote{v}, votes.Process{
		Steps: []votes.ProcessStep{
			{Label: "Nationalrat", Detail: "Erstrat · 09.03.2026 · angenommen, mit Änderungen am Entwurf", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Ständerat", Detail: "Zweitrat · 03.06.2026 · angenommen, mit Abweichungen", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Differenzen und Einigungskonferenz", Detail: "16.–30.09.2026 · bereinigt", State: votes.StepDone},
			{Label: "Schlussabstimmung Ständerat", Detail: "02.10.2026 · angenommen, 37:0", State: votes.StepDone, Verdict: votes.VerdictAdopted},
			{Label: "Schlussabstimmung Nationalrat", Detail: "02.10.2026 · angenommen, 133:24", State: votes.StepCompleted},
			{Label: "Referendumsfrist", Detail: "100 Tage", State: votes.StepNext},
		},
		StatusLabel: "Stand der Beratungen:",
		Next:        "Vom Parlament angenommen. Nächster Schritt: Referendumsfrist, 100 Tage ab Veröffentlichung im Bundesblatt",
		VoteAbout:   lsvaFinal,
	})
}
