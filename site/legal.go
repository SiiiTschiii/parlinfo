package site

// legalPath is the legal notice's directory below each language: /de/legal/.
const legalPath = "legal/"

// OperatorInfo is the name and postal address of whoever runs the site.
type OperatorInfo struct {
	Name   string
	Street string
	City   string
}

// Operator is who runs parlinfo. The legal notice shows it in full because the
// payment providers require it: TWINT, for one, only approves a site that names
// a sole proprietor by first and last name, with legal form and street address.
// It has to match what the payment account is registered under.
var Operator = OperatorInfo{
	Name:   "Christof Gerber",
	Street: "Martastrasse 141",
	City:   "8003 Zürich",
}

// LegalText is the legal notice and terms of use in one language.
type LegalText struct {
	Title     string // heading, <title> and footer link
	Operator  string // heading above the operator's details
	LegalForm string
	Country   string
	Terms     string // heading above the terms
	Sections  []LegalSection
}

// LegalSection is one titled paragraph of the terms.
type LegalSection struct {
	Title string
	Text  string
}

// LegalTexts holds the legal notice by language code. The sections are the
// same, in the same order, in every language.
var LegalTexts = map[string]LegalText{
	"de": {
		Title:     "Impressum und Nutzungsbedingungen",
		Operator:  "Betreiber",
		LegalForm: "Einzelunternehmen",
		Country:   "Schweiz",
		Terms:     "Nutzungsbedingungen",
		Sections: []LegalSection{
			{"Angebot", "parlinfo veröffentlicht Entscheide Schweizer Parlamente auf Social Media. Das Angebot ist kostenlos. Die Angaben stammen aus öffentlichen Quellen und erfolgen ohne Gewähr; massgebend sind die amtlichen Veröffentlichungen der Parlamente."},
			{"Freiwillige Beiträge", "Wer parlinfo unterstützen möchte, kann einen freiwilligen Beitrag leisten. Er ist an keine Gegenleistung geknüpft und schaltet keine Inhalte frei. parlinfo ist keine steuerbefreite Organisation; Beiträge können nicht als Spende von den Steuern abgezogen werden."},
			{"Zahlung", "Betrag und Währung werden vor dem Bezahlen angezeigt. Die Zahlung wickelt ein externer Zahlungsdienstleister ab, für den dessen eigene Bedingungen und Datenschutzbestimmungen gelten."},
			{"Rückerstattung", "Wer einen Beitrag zurückerhalten möchte, meldet sich innert 30 Tagen nach der Zahlung per E-Mail. Der Betrag wird über das ursprüngliche Zahlungsmittel zurückerstattet."},
			{"Anwendbares Recht", "Es gilt Schweizer Recht. Zwingende gesetzliche Bestimmungen bleiben vorbehalten."},
		},
	},
	"fr": {
		Title:     "Mentions légales et conditions d’utilisation",
		Operator:  "Exploitant",
		LegalForm: "Entreprise individuelle",
		Country:   "Suisse",
		Terms:     "Conditions d’utilisation",
		Sections: []LegalSection{
			{"Offre", "parlinfo publie les décisions des parlements suisses sur les réseaux sociaux. L’offre est gratuite. Les informations proviennent de sources publiques et sont fournies sans garantie ; seules les publications officielles des parlements font foi."},
			{"Contributions volontaires", "Les personnes qui souhaitent soutenir parlinfo peuvent verser une contribution volontaire. Elle ne donne droit à aucune contrepartie et ne débloque aucun contenu. parlinfo n’est pas une organisation exonérée d’impôts ; les contributions ne sont pas déductibles fiscalement au titre de dons."},
			{"Paiement", "Le montant et la monnaie sont affichés avant le paiement. Le paiement est traité par un prestataire externe, soumis à ses propres conditions et règles de protection des données."},
			{"Remboursement", "Pour obtenir le remboursement d’une contribution, il suffit d’écrire un e-mail dans les 30 jours suivant le paiement. Le montant est remboursé par le moyen de paiement d’origine."},
			{"Droit applicable", "Le droit suisse est applicable. Les dispositions légales impératives demeurent réservées."},
		},
	},
	"it": {
		Title:     "Note legali e condizioni d’uso",
		Operator:  "Gestore",
		LegalForm: "Ditta individuale",
		Country:   "Svizzera",
		Terms:     "Condizioni d’uso",
		Sections: []LegalSection{
			{"Offerta", "parlinfo pubblica le decisioni dei parlamenti svizzeri sui social media. L’offerta è gratuita. Le informazioni provengono da fonti pubbliche e sono fornite senza garanzia; fanno stato le pubblicazioni ufficiali dei parlamenti."},
			{"Contributi volontari", "Chi desidera sostenere parlinfo può versare un contributo volontario. Il contributo non dà diritto ad alcuna controprestazione e non sblocca alcun contenuto. parlinfo non è un’organizzazione esente da imposte; i contributi non sono deducibili fiscalmente come donazioni."}, //nolint:misspell // Italian
			{"Pagamento", "L’importo e la valuta sono indicati prima del pagamento. Il pagamento è gestito da un fornitore esterno, soggetto alle proprie condizioni e disposizioni sulla protezione dei dati."},
			{"Rimborso", "Per ottenere il rimborso di un contributo basta scrivere un’e-mail entro 30 giorni dal pagamento. L’importo viene rimborsato tramite il mezzo di pagamento originario."}, //nolint:misspell // Italian
			{"Diritto applicabile", "Si applica il diritto svizzero. Sono fatte salve le disposizioni legali imperative."},                                                                         //nolint:misspell // Italian
		},
	},
	"en": {
		Title:     "Legal notice and terms of use",
		Operator:  "Operator",
		LegalForm: "Einzelunternehmen", // the Swiss legal form, left untranslated
		Country:   "Switzerland",
		Terms:     "Terms of use",
		Sections: []LegalSection{
			{"Service", "parlinfo publishes the decisions of Swiss parliaments on social media. The service is free of charge. The information comes from public sources and is provided without guarantee; only the official publications of the parliaments are authoritative."},
			{"Voluntary contributions", "Anyone who wishes to support parlinfo can make a voluntary contribution. It does not entitle the contributor to anything in return and does not unlock any content. parlinfo is not a tax-exempt organization; contributions cannot be deducted from taxes as donations."},
			{"Payment", "The amount and currency are shown before payment. Payments are processed by an external payment provider, whose own terms and privacy policy apply."},
			{"Refunds", "To have a contribution refunded, send an email within 30 days of the payment. The amount is refunded to the original means of payment."},
			{"Applicable law", "Swiss law applies. Mandatory statutory provisions remain reserved."},
		},
	},
}
