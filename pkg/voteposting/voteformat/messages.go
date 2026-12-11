package voteformat

import "github.com/siiitschiii/parlinfo/pkg/votes"

// Words is the fixed wording of a post in one language: every label,
// connective and hint a post carries that does not come from the source.
//
// Wording only the Zürich bodies reach — quorum and Ausgabenbremse labels, the
// Wahlgeschäft notice — stays German literals where it is used, because
// nothing posts it in another language and a translation nobody reads is a
// translation nobody checks.
type Words struct {
	Accepted       string
	Rejected       string
	Yes            string
	No             string
	AbstainShort   string // stats line and card, with a dot
	AbsentShort    string // stats line and card, with a dot
	AbstainHeader  string // Fraktion header, without one
	AbsentHeader   string // Fraktion header, without one
	AbstainLong    string // long counts line
	AbsentLong     string // long counts line
	Fraktionen     string // "🏛️ Fraktionen (…):"
	Vote           string // headline without a date
	VoteOn         string // headline before the date
	VoteNumbered   string // fmt verb: the ordinal
	VoteNo         string // fmt verb: the number the source publishes for a vote
	VoteNoOn       string // fmt verb: headline of a numbered lone vote, before the date
	OnlyFinalVotes string // why a post shows only some of a business's votes
	OtherVote      string // the one vote of the business the post leaves out
	OtherVotes     string // fmt verb: how many votes of the business the post leaves out
	AuthorsBy      string // between the business type and its authors
	ByFraktion     string // between the business type and the Fraktion that filed it
	ByCanton       string // fmt verb: the canton that filed a Standesinitiative, after the type
	LeaveGiven     string // an initiative's verdict when it carried
	NoLeaveGiven   string // an initiative's verdict when it did not
	And            string // before the last of several authors
	AndOthers      string // after a capped author list
	MoreSignatures string // signatories shed for length, after one was named
	By             string // signatories shed for length, none named, no business type
	TookOverBy     string // members who took a business over
	CoSignedBy     string // co-signers
	LinkBusiness   string
	LinkProtocol   string
	LinkVideo      string
	LinkSitting    string
	LinkBulletin   string
	LinkVote       string
	ThreadHint     string
	CaptionCut     string // Instagram, when the caption had to drop votes
	CarouselCut    string // fmt verbs: Instagram's image cap, images shown and made
	CardOverview   string // fmt verb: how many votes the card lists
	OverviewMore   string // fmt verb: how many rows the card dropped
	NextStep       string // opens the line on what happens to a business next
	StepSkipped    string // the process card's placeholder for one step left out
	StepsSkipped   string // fmt verb: the same for several
	StepDone       string // alt text: a step taken before this vote
	StepThisVote   string // alt text: the step this vote took
	StepOpen       string // alt text: the step still to come

	// The summary card: what a business asks for or changes (votes.Summary).
	AsksMotion     string // heading, a motion
	AsksPostulate  string // heading, a postulate
	AsksInitiative string // heading, a parliamentary initiative
	AsksCanton     string // heading, a Standesinitiative
	Changes        string // heading, a bill or a drafted initiative
	AskedLabel     string // section label: what a drafted initiative asked for
	DraftLabel     string // section label: how the draft carries it out
	SubmittedText  string // source line: the text a business was filed with, as parlament.ch names it
	FullText       string // footer: where the whole text is
	VoteOfTotal    string // fmt verbs: a result card's place among the group's votes
}

// german is the reference: it is what every post said before there were other
// languages, and what any other language falls back to.
//
// French and Italian follow parlament.ch's own vocabulary where it has one
// ("Objet", "Oggetto", "Procès-verbal", "Bollettino"), so a reader who clicks
// through finds the same words on the other side. TestWordsAreComplete keeps
// a field from being left empty, which would print nothing in a post.
var (
	german = Words{
		Accepted:       "Angenommen",
		Rejected:       "Abgelehnt",
		Yes:            "Ja",
		No:             "Nein",
		AbstainShort:   "Enth.",
		AbsentShort:    "Abw.",
		AbstainHeader:  "Enth",
		AbsentHeader:   "Abw",
		AbstainLong:    "Enthaltung",
		AbsentLong:     "Abwesend",
		Fraktionen:     "Fraktionen",
		Vote:           "Abstimmung",
		VoteOn:         "Abstimmung vom",
		VoteNumbered:   "Abstimmung %d",
		VoteNo:         "Nr. %s",
		VoteNoOn:       "Abstimmung Nr. %s vom",
		OnlyFinalVotes: "Gepostet werden nur Gesamt- und Schlussabstimmungen.",
		OtherVote:      "Die übrige Abstimmung zu diesem Geschäft ist nicht abgebildet.",
		OtherVotes:     "Die übrigen %d Abstimmungen zu diesem Geschäft sind nicht abgebildet.",
		AuthorsBy:      "von",
		ByFraktion:     "der",
		ByCanton:       " des Kantons %s",
		LeaveGiven:     "Folge gegeben",
		NoLeaveGiven:   "Keine Folge gegeben",
		And:            "und",
		AndOthers:      "u. a.",
		MoreSignatures: "Weitere Unterzeichnende",
		By:             "Von",
		TookOverBy:     "Übernommen von",
		CoSignedBy:     "Mitunterzeichnet von",
		LinkBusiness:   "Geschäft",
		LinkProtocol:   "Protokoll",
		LinkVideo:      "Video",
		LinkSitting:    "Sitzung",
		LinkBulletin:   "Bulletin",
		LinkVote:       "Abstimmung",
		ThreadHint:     "Details im Thread",
		CaptionCut:     "Gekürzt – weitere Teilabstimmungen im Link.",
		CarouselCut:    "Unvollständig – Instagram zeigt höchstens %d Bilder, hier %d von %d; alle Abstimmungen im Link.",
		CardOverview:   "%d Abstimmungen",
		OverviewMore:   "… und %d weitere Abstimmungen",
		NextStep:       "Nächster Schritt:",
		StepSkipped:    "1 weiterer Schritt",
		StepsSkipped:   "%d weitere Schritte",
		StepDone:       "Erledigt",
		StepThisVote:   "Diese Abstimmung",
		StepOpen:       "Noch offen",
		AsksMotion:     "Was verlangt die Motion?",
		AsksPostulate:  "Was verlangt das Postulat?",
		AsksInitiative: "Was verlangt die Initiative?",
		AsksCanton:     "Was verlangt der Kanton?",
		Changes:        "Was ändert die Vorlage?",
		AskedLabel:     "Die Initiative verlangte",
		DraftLabel:     "So wird sie umgesetzt",
		SubmittedText:  "Eingereichter Text",
		FullText:       "Ganzer Text auf parlament.ch",
		VoteOfTotal:    "Abstimmung %d von %d",
	}
	french = Words{
		Accepted:       "Accepté",
		Rejected:       "Rejeté",
		Yes:            "Oui",
		No:             "Non",
		AbstainShort:   "Abst.",
		AbsentShort:    "Abs.",
		AbstainHeader:  "Abst",
		AbsentHeader:   "Abs",
		AbstainLong:    "Abstentions",
		AbsentLong:     "Absents",
		Fraktionen:     "Groupes",
		Vote:           "Vote",
		VoteOn:         "Vote du",
		VoteNumbered:   "Vote %d",
		VoteNo:         "n° %s",
		VoteNoOn:       "Vote n° %s du",
		OnlyFinalVotes: "Seuls les votes sur l’ensemble et les votes finaux sont publiés.",
		OtherVote:      "L’autre vote sur cet objet n’est pas repris.",
		OtherVotes:     "Les %d autres votes sur cet objet ne sont pas repris.",
		AuthorsBy:      "de",
		ByFraktion:     "du",
		ByCanton:       " (%s)",
		LeaveGiven:     "Suite donnée",
		NoLeaveGiven:   "Pas de suite donnée",
		And:            "et",
		AndOthers:      "et al.",
		MoreSignatures: "Autres signataires",
		By:             "De",
		TookOverBy:     "Repris par",
		CoSignedBy:     "Cosigné par",
		LinkBusiness:   "Objet",
		LinkProtocol:   "Procès-verbal",
		LinkVideo:      "Vidéo",
		LinkSitting:    "Séance",
		LinkBulletin:   "Bulletin",
		LinkVote:       "Vote",
		ThreadHint:     "Détails dans le fil",
		CaptionCut:     "Abrégé – autres votes dans le lien.",
		CarouselCut:    "Incomplet – Instagram affiche au plus %d images, ici %d sur %d ; tous les votes dans le lien.",
		CardOverview:   "%d votes",
		OverviewMore:   "… et %d autres votes",
		NextStep:       "Prochaine étape :",
		StepSkipped:    "1 autre étape",
		StepsSkipped:   "%d autres étapes",
		StepDone:       "Fait",
		StepThisVote:   "Ce vote",
		StepOpen:       "À venir",
		AsksMotion:     "Que demande la motion ?",
		AsksPostulate:  "Que demande le postulat ?",
		AsksInitiative: "Que demande l’initiative ?",
		AsksCanton:     "Que demande le canton ?",
		Changes:        "Que change le projet ?",
		AskedLabel:     "L’initiative demandait",
		DraftLabel:     "Sa mise en œuvre",
		SubmittedText:  "Texte déposé",
		FullText:       "Texte intégral sur parlament.ch",
		VoteOfTotal:    "Vote %d sur %d",
	}
	italian = Words{
		Accepted:       "Accettato",
		Rejected:       "Respinto",
		Yes:            "Sì",
		No:             "No",
		AbstainShort:   "Ast.",
		AbsentShort:    "Ass.",
		AbstainHeader:  "Ast",
		AbsentHeader:   "Ass",
		AbstainLong:    "Astensioni",
		AbsentLong:     "Assenti",
		Fraktionen:     "Gruppi",
		Vote:           "Votazione",
		VoteOn:         "Votazione del",
		VoteNumbered:   "Votazione %d",
		VoteNo:         "n. %s",
		VoteNoOn:       "Votazione n. %s del",
		OnlyFinalVotes: "Sono pubblicate solo le votazioni sul complesso e le votazioni finali.",
		OtherVote:      "L’altra votazione su questo oggetto non è ripresa.",
		OtherVotes:     "Le altre %d votazioni su questo oggetto non sono riprese.",
		AuthorsBy:      "di",
		ByFraktion:     "del",
		ByCanton:       " (%s)",
		LeaveGiven:     "Dato seguito",
		NoLeaveGiven:   "Non dato seguito",
		And:            "e",
		AndOthers:      "e altri",
		MoreSignatures: "Altri firmatari",
		By:             "Di",
		TookOverBy:     "Ripreso da",
		CoSignedBy:     "Cofirmato da",
		LinkBusiness:   "Oggetto",
		LinkProtocol:   "Protocollo",
		LinkVideo:      "Video",
		LinkSitting:    "Seduta",
		LinkBulletin:   "Bollettino",
		LinkVote:       "Votazione",
		ThreadHint:     "Dettagli nel thread",
		CaptionCut:     "Abbreviato – altre votazioni nel link.",                                                           //nolint:misspell // Italian
		CarouselCut:    "Incompleto – Instagram mostra al massimo %d immagini, qui %d su %d; tutte le votazioni nel link.", //nolint:misspell // Italian
		CardOverview:   "%d votazioni",
		OverviewMore:   "… e altre %d votazioni",
		NextStep:       "Prossima tappa:",
		StepSkipped:    "1 altra tappa",
		StepsSkipped:   "altre %d tappe",
		StepDone:       "Svolto",
		StepThisVote:   "Questa votazione",
		StepOpen:       "Da svolgere",
		AsksMotion:     "Cosa chiede la mozione?",
		AsksPostulate:  "Cosa chiede il postulato?",
		AsksInitiative: "Cosa chiede l’iniziativa?",
		AsksCanton:     "Cosa chiede il Cantone?",
		Changes:        "Cosa cambia il progetto?",
		AskedLabel:     "L’iniziativa chiedeva",
		DraftLabel:     "Come viene attuata",
		SubmittedText:  "Testo depositato",
		FullText:       "Testo integrale su parlament.ch",
		VoteOfTotal:    "Votazione %d di %d",
	}
)

// W returns the wording for a language, German for any other.
func W(l votes.Language) Words {
	switch l {
	case votes.French:
		return french
	case votes.Italian:
		return italian
	default:
		return german
	}
}

// groupLanguage is the language a group's post is written in.
func groupLanguage(group []votes.Vote) votes.Language {
	if len(group) == 0 {
		return votes.German
	}
	return group[0].Language.OrGerman()
}
