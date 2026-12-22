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

// LegalText is the legal notice, terms of use and privacy policy in one language.
type LegalText struct {
	Title     string // heading, <title> and footer link
	Operator  string // heading above the operator's details
	LegalForm string
	Country   string
	Terms     string // heading above the terms
	Sections  []LegalSection

	// The privacy policy describes what the site and the services behind it
	// do: a new service, analytics or an embed has to be added here.
	Privacy         string // heading above it
	PrivacySections []LegalSection
}

// LegalSection is one titled paragraph of the terms or the privacy policy.
type LegalSection struct {
	Title string
	Text  string
}

// LegalTexts holds the legal notice by language code. The sections are the
// same, in the same order, in every language.
var LegalTexts = map[string]LegalText{
	"de": {
		Title:     "Impressum, Nutzungsbedingungen und Datenschutz",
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
		Privacy: "Datenschutz",
		PrivacySections: []LegalSection{
			{"Website", "parlinfo.ch setzt keine Cookies und misst keine Besuche. Die Website wird bei GitHub Pages gehostet; GitHub (USA) verarbeitet dabei technische Daten wie die IP-Adresse, um sie auszuliefern und zu schützen. Die Verbindung ist verschlüsselt."},
			{"Beiträge", "Zahlungen wickelt Stripe (Irland und USA) ab. Stripe erhebt dafür E-Mail-Adresse, Zahlungsangaben und technische Daten. parlinfo sieht Name, E-Mail-Adresse, Betrag und Zahlungsart, aber nie die vollständige Kartennummer, und verwendet diese Angaben nur für Abwicklung, Rückerstattung und Buchhaltung."},
			{"Kontakt", "Wer eine E-Mail schreibt, übermittelt Adresse und Inhalt der Nachricht. Beides dient nur der Beantwortung. Das Postfach liegt bei Proton (Schweiz)."},
			{"Personen in den Posts", "Die Posts nennen Mitglieder der Parlamente in ihrer amtlichen Funktion. Die Angaben stammen aus öffentlichen Quellen. Für die Plattformen selbst gelten deren Datenschutzbestimmungen."},
			{"Aufbewahrung und Rechte", "Daten werden nur so lange aufbewahrt, wie es für diese Zwecke nötig oder gesetzlich vorgeschrieben ist, und nicht verkauft. Auskunft, Berichtigung oder Löschung können per E-Mail an die oben genannte Adresse verlangt werden."},
		},
	},
	"fr": {
		Title:     "Mentions légales, conditions et confidentialité",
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
		Privacy: "Protection des données",
		PrivacySections: []LegalSection{
			{"Site web", "parlinfo.ch n’utilise pas de cookies et ne mesure pas les visites. Le site est hébergé par GitHub Pages ; GitHub (États-Unis) traite à cette fin des données techniques telles que l’adresse IP, pour le diffuser et le protéger. La connexion est chiffrée."},
			{"Contributions", "Les paiements sont traités par Stripe (Irlande et États-Unis). Stripe collecte à cet effet l’adresse e-mail, les données de paiement et des données techniques. parlinfo voit le nom, l’adresse e-mail, le montant et le moyen de paiement, mais jamais le numéro de carte complet, et n’utilise ces données que pour le traitement, les remboursements et la comptabilité."}, //nolint:misspell // French
			{"Contact", "Écrire un e-mail transmet l’adresse et le contenu du message. Ils ne servent qu’à y répondre. La boîte de réception est hébergée par Proton (Suisse)."},
			{"Personnes citées sur les réseaux sociaux", "Les publications nomment des membres des parlements dans leur fonction officielle. Les informations proviennent de sources publiques. Les plateformes elles-mêmes sont soumises à leurs propres règles de protection des données."},
			{"Conservation et droits", "Les données ne sont conservées que le temps nécessaire à ces fins ou exigé par la loi, et ne sont pas vendues. L’accès, la rectification ou l’effacement peuvent être demandés par e-mail à l’adresse ci-dessus."},
		},
	},
	"it": {
		Title:     "Note legali, condizioni e privacy",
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
		Privacy: "Protezione dei dati",
		PrivacySections: []LegalSection{
			{"Sito web", "parlinfo.ch non usa cookie e non misura le visite. Il sito è ospitato su GitHub Pages; GitHub (Stati Uniti) tratta a tal fine dati tecnici come l’indirizzo IP, per fornirlo e proteggerlo. La connessione è cifrata."},
			{"Contributi", "I pagamenti sono gestiti da Stripe (Irlanda e Stati Uniti). Stripe raccoglie a tale scopo l’indirizzo e-mail, i dati di pagamento e dati tecnici. parlinfo vede il nome, l’indirizzo e-mail, l’importo e il mezzo di pagamento, ma mai il numero completo della carta, e usa questi dati solo per la gestione, i rimborsi e la contabilità."},
			{"Contatto", "Chi scrive un’e-mail trasmette l’indirizzo e il contenuto del messaggio. Servono solo per rispondere. La casella di posta è ospitata da Proton (Svizzera)."},
			{"Persone citate sui social media", "I post nominano membri dei parlamenti nella loro funzione ufficiale. Le informazioni provengono da fonti pubbliche. Per le piattaforme stesse valgono le rispettive disposizioni sulla protezione dei dati."},
			{"Conservazione e diritti", "I dati sono conservati solo per il tempo necessario a questi scopi o prescritto dalla legge, e non sono venduti. L’accesso, la rettifica o la cancellazione possono essere richiesti per e-mail all’indirizzo indicato sopra."}, //nolint:misspell // Italian
		},
	},
	"en": {
		Title:     "Legal notice, terms and privacy",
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
		Privacy: "Privacy",
		PrivacySections: []LegalSection{
			{"Website", "parlinfo.ch sets no cookies and does not measure visits. The site is hosted on GitHub Pages; GitHub (USA) processes technical data such as the IP address in order to deliver and protect it. The connection is encrypted."},
			{"Contributions", "Payments are processed by Stripe (Ireland and USA). Stripe collects the email address, payment details and technical data for this. parlinfo sees the name, email address, amount and payment method, but never the full card number, and uses this information only for processing, refunds and accounting."},
			{"Contact", "Writing an email transmits the address and the content of the message. Both are used only to reply. The mailbox is hosted by Proton (Switzerland)."},
			{"People named on social media", "The posts name members of the parliaments in their official capacity. The information comes from public sources. The platforms themselves are subject to their own privacy policies."},
			{"Retention and rights", "Data is kept only as long as needed for these purposes or required by law, and is not sold. Access, correction or deletion can be requested by email at the address above."},
		},
	},
}
