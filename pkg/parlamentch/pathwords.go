package parlamentch

import (
	"fmt"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// pathWords are the words of a bill's path across both chambers (see
// billPath), in each language. They follow the status cards #202 benchmarks
// on 25.058: one vocabulary for every step, whichever card it is on.
//
// Where parlament.ch has a word for a step it is the service's: its council
// and status names ("Einigungskonferenz", "Schlussabstimmung"), the
// Parlamentswörterbuch's ("Erstrat", "Zweitrat", "Differenzbereinigung",
// "Referendumsfrist"). What a council's decision did to the draft is said in
// the result's own words ("angenommen, mit Abweichungen") rather than the
// service's codes ("Abweichung", "Beschluss abweichend vom Entwurf"), which
// name the procedure, not the outcome, and read as the opposite of an
// adoption.
type pathWords struct {
	councils        [3]string // by council code: Nationalrat, Ständerat
	committees      [3]string // the committee of each council, as a step's label
	finals          [3]string // each council's Schlussabstimmung, as a step's label
	nextFinal       [3]string // "Schlussabstimmung im Nationalrat", as the next step
	nextCommittee   [3]string // "Vorberatung in der Kommission des Ständerats", as the next step
	nextDiffs       [3]string // "Differenzbereinigung, zuerst in der Kommission des Nationalrats"
	federalCouncil  string
	message         string
	preconsultation string
	first, second   string // Erstrat, Zweitrat
	overall         string // Gesamtabstimmung, before a verdict
	adopted         string
	rejected        string
	changedDraft    string // ResolutionId 52
	withDiffs       string // ResolutionId 37, as the Zweitrat's first reading
	agreed          string // ResolutionId 3, as the Zweitrat's first reading
	notEntered      string // ResolutionId 67 and 63
	// overallNo is the text the service records, uncoded, for a rejection in
	// the Gesamtabstimmung (resolutionOverallNoText): without the coded 63's
	// "(= Nichteintreten)", which a rejected Voranschlag is not.
	overallNo       string
	diffs           string
	firstIn         string // "zuerst", before the committee the Differenzbereinigung starts in
	resolved        string
	conference      string
	conferenceBoth  string
	diffsConference string
	finalsBoth      string
	referendum      string
	referendumDays  string
	doneReferendum  string // the status line after both final votes on a law
	doneParliament  string // the status line after both final votes on any other bill
	rounds          func(perCouncil, nationalrat, standerat int) string

	// The words of a motion's or postulate's path (see filedPath). French
	// and Italian agree them with the business: la motion, le postulat; la
	// mozione, il postulato.
	filed         string // "eingereicht", after the day it was filed
	proposes      string // "Antrag", before the Bundesrat's proposal
	motionWords   filedOutcomes
	postulatWords filedOutcomes

	// The words of an initiative's Vorprüfung (see initiativePath).
	leaveGiven   string
	noLeave      string
	precheck     string    // "Vorprüfung", a committee's step to come
	nextPrecheck [3]string // "Vorprüfung in der Kommission des Ständerats"
	drafting     string    // "Ausarbeitung einer Vorlage"
	nextDrafting [3]string // "… durch die Kommission des Nationalrats"
}

// filedOutcomes are what a council's decision did to a motion or postulate.
type filedOutcomes struct {
	adopted, rejected, amended string
}

func deRounds(per, nr, sr int) string {
	words := map[int]string{1: "eine Runde", 2: "zwei Runden", 3: "drei Runden", 4: "vier Runden"}
	if per > 0 {
		if w, ok := words[per]; ok {
			return "je " + w + " pro Rat"
		}
		return fmt.Sprintf("je %d Runden pro Rat", per)
	}
	return "Nationalrat " + deRound(nr) + ", Ständerat " + deRound(sr)
}

func deRound(n int) string {
	switch n {
	case 0:
		return "keine Runde"
	case 1:
		return "eine Runde"
	}
	return fmt.Sprintf("%d Runden", n)
}

func frRounds(per, nr, sr int) string {
	if per > 0 {
		if per == 1 {
			return "un tour par conseil"
		}
		return fmt.Sprintf("%d tours par conseil", per)
	}
	return fmt.Sprintf("Conseil national %s, Conseil des Etats %s", frTours(nr), frTours(sr))
}

func frTours(n int) string {
	if n <= 1 {
		return fmt.Sprintf("%d tour", n)
	}
	return fmt.Sprintf("%d tours", n)
}

func itRounds(per, nr, sr int) string {
	if per > 0 {
		if per == 1 {
			return "un giro per Camera"
		}
		return fmt.Sprintf("%d giri per Camera", per)
	}
	return fmt.Sprintf("Consiglio nazionale %s, Consiglio degli Stati %s", itGiri(nr), itGiri(sr))
}

func itGiri(n int) string {
	if n == 1 {
		return "un giro"
	}
	return fmt.Sprintf("%d giri", n)
}

var pathWordsByLanguage = map[votes.Language]pathWords{
	votes.German: {
		councils:        [3]string{"", "Nationalrat", "Ständerat"},
		committees:      [3]string{"", "Kommission des Nationalrats", "Kommission des Ständerats"},
		finals:          [3]string{"", "Schlussabstimmung Nationalrat", "Schlussabstimmung Ständerat"},
		nextFinal:       [3]string{"", "Schlussabstimmung im Nationalrat", "Schlussabstimmung im Ständerat"},
		nextCommittee:   [3]string{"", "Vorberatung in der Kommission des Nationalrats", "Vorberatung in der Kommission des Ständerats"},
		nextDiffs:       [3]string{"", "Differenzbereinigung, zuerst in der Kommission des Nationalrats", "Differenzbereinigung, zuerst in der Kommission des Ständerats"},
		federalCouncil:  "Bundesrat",
		message:         "Botschaft",
		preconsultation: "Vorberatung",
		first:           "Erstrat",
		second:          "Zweitrat",
		overall:         "Gesamtabstimmung",
		adopted:         "angenommen",
		rejected:        "abgelehnt",
		changedDraft:    "angenommen, mit Änderungen am Entwurf",
		withDiffs:       "angenommen, mit Abweichungen",
		agreed:          "angenommen, ohne Abweichungen",
		notEntered:      "Nichteintreten",
		overallNo:       "Ablehnung in der Gesamtabstimmung",
		diffs:           "Differenzbereinigung",
		firstIn:         "zuerst",
		resolved:        "bereinigt",
		conference:      "Einigungskonferenz",
		conferenceBoth:  "Antrag von beiden Räten angenommen",
		diffsConference: "Differenzen und Einigungskonferenz",
		finalsBoth:      "Schlussabstimmungen beider Räte",
		referendum:      "Referendumsfrist",
		referendumDays:  "100 Tage",
		doneReferendum:  "Vom Parlament angenommen. Nächster Schritt: Referendumsfrist, 100 Tage ab Veröffentlichung im Bundesblatt",
		doneParliament:  "Vom Parlament angenommen.",
		rounds:          deRounds,
		filed:           "eingereicht",
		proposes:        "Antrag",
		motionWords:     filedOutcomes{adopted: "angenommen", rejected: "abgelehnt", amended: "angenommen, mit Änderung"},
		postulatWords:   filedOutcomes{adopted: "angenommen", rejected: "abgelehnt", amended: "angenommen, mit Änderung"},
		leaveGiven:      "Folge gegeben",
		noLeave:         "keine Folge gegeben",
		precheck:        "Vorprüfung",
		nextPrecheck:    [3]string{"", "Vorprüfung in der Kommission des Nationalrats", "Vorprüfung in der Kommission des Ständerats"},
		drafting:        "Ausarbeitung einer Vorlage",
		nextDrafting:    [3]string{"", "Ausarbeitung einer Vorlage durch die Kommission des Nationalrats", "Ausarbeitung einer Vorlage durch die Kommission des Ständerats"},
	},
	votes.French: {
		councils:        [3]string{"", "Conseil national", "Conseil des Etats"},
		committees:      [3]string{"", "Commission du Conseil national", "Commission du Conseil des Etats"},
		finals:          [3]string{"", "Vote final au Conseil national", "Vote final au Conseil des Etats"},
		nextFinal:       [3]string{"", "Vote final au Conseil national", "Vote final au Conseil des Etats"},
		nextCommittee:   [3]string{"", "Examen préalable par la commission du Conseil national", "Examen préalable par la commission du Conseil des Etats"},
		nextDiffs:       [3]string{"", "Elimination des divergences, d’abord à la commission du Conseil national", "Elimination des divergences, d’abord à la commission du Conseil des Etats"},
		federalCouncil:  "Conseil fédéral",
		message:         "Message",
		preconsultation: "Examen préalable",
		first:           "Premier conseil",
		second:          "Second conseil",
		overall:         "Vote sur l’ensemble",
		adopted:         "adopté",
		rejected:        "rejeté",
		changedDraft:    "adopté, avec modifications du projet",
		withDiffs:       "adopté, avec divergences",
		agreed:          "adopté, sans divergences",
		notEntered:      "Non-entrée en matière",
		overallNo:       "Rejet au vote sur l’ensemble",
		diffs:           "Elimination des divergences",
		firstIn:         "d’abord",
		resolved:        "éliminées",
		conference:      "Conférence de conciliation",
		conferenceBoth:  "proposition adoptée par les deux conseils",
		diffsConference: "Divergences et conférence de conciliation",
		finalsBoth:      "Votes finaux des deux conseils",
		referendum:      "Délai référendaire",
		referendumDays:  "100 jours",
		doneReferendum:  "Adopté par le Parlement. Prochaine étape: délai référendaire de 100 jours dès la publication dans la Feuille fédérale",
		doneParliament:  "Adopté par le Parlement.",
		rounds:          frRounds,
		filed:           "dépôt",
		proposes:        "Proposition",
		motionWords:     filedOutcomes{adopted: "adoptée", rejected: "rejetée", amended: "adoptée, avec modification"},
		postulatWords:   filedOutcomes{adopted: "adopté", rejected: "rejeté", amended: "adopté, avec modification"},
		leaveGiven:      "donné suite",
		noLeave:         "pas donné suite",
		precheck:        "Examen préalable",
		nextPrecheck:    [3]string{"", "Examen préalable par la commission du Conseil national", "Examen préalable par la commission du Conseil des Etats"},
		drafting:        "Elaboration d’un projet",
		nextDrafting:    [3]string{"", "Elaboration d’un projet par la commission du Conseil national", "Elaboration d’un projet par la commission du Conseil des Etats"},
	},
	votes.Italian: {
		councils:        [3]string{"", "Consiglio nazionale", "Consiglio degli Stati"},
		committees:      [3]string{"", "Commissione del Consiglio nazionale", "Commissione del Consiglio degli Stati"},
		finals:          [3]string{"", "Votazione finale Consiglio nazionale", "Votazione finale Consiglio degli Stati"},
		nextFinal:       [3]string{"", "Votazione finale al Consiglio nazionale", "Votazione finale al Consiglio degli Stati"},
		nextCommittee:   [3]string{"", "Esame preliminare nella commissione del Consiglio nazionale", "Esame preliminare nella commissione del Consiglio degli Stati"},
		nextDiffs:       [3]string{"", "Appianamento delle divergenze, prima nella commissione del Consiglio nazionale", "Appianamento delle divergenze, prima nella commissione del Consiglio degli Stati"},
		federalCouncil:  "Consiglio federale",
		message:         "Messaggio",
		preconsultation: "Esame preliminare",
		first:           "Camera prioritaria",
		second:          "Seconda Camera",
		overall:         "Votazione sul complesso",
		adopted:         "approvato",
		rejected:        "respinto",
		changedDraft:    "approvato, con modifiche al disegno",
		withDiffs:       "approvato, con divergenze",
		agreed:          "approvato, senza divergenze",
		notEntered:      "Non entrata in materia",
		overallNo:       "Reiezione nella votazione sul complesso",
		diffs:           "Appianamento delle divergenze",
		firstIn:         "prima",
		resolved:        "appianate",
		conference:      "Conferenza di conciliazione",
		conferenceBoth:  "proposta approvata da entrambe le Camere",
		diffsConference: "Divergenze e conferenza di conciliazione",
		finalsBoth:      "Votazioni finali delle due Camere",
		referendum:      "Termine di referendum",
		referendumDays:  "100 giorni",
		doneReferendum:  "Approvato dal Parlamento. Prossima tappa: termine di referendum di 100 giorni dalla pubblicazione nel Foglio federale",
		doneParliament:  "Approvato dal Parlamento.",
		rounds:          itRounds,
		filed:           "deposito",
		proposes:        "Proposta",
		motionWords:     filedOutcomes{adopted: "accolta", rejected: "respinta", amended: "accolta, con modifica"},
		postulatWords:   filedOutcomes{adopted: "accolto", rejected: "respinto", amended: "accolto, con modifica"},
		leaveGiven:      "dato seguito",
		noLeave:         "non dato seguito",
		precheck:        "Esame preliminare",
		nextPrecheck:    [3]string{"", "Esame preliminare nella commissione del Consiglio nazionale", "Esame preliminare nella commissione del Consiglio degli Stati"},
		drafting:        "Elaborazione di un progetto",
		nextDrafting:    [3]string{"", "Elaborazione di un progetto da parte della commissione del Consiglio nazionale", "Elaborazione di un progetto da parte della commissione del Consiglio degli Stati"},
	},
}

func (c *Client) pathWords() pathWords {
	if w, ok := pathWordsByLanguage[c.language()]; ok {
		return w
	}
	return pathWordsByLanguage[votes.German]
}
