package site

// Domain is where the site is served. It is also the content of the CNAME
// file, which is what tells GitHub Pages to serve the branch there.
const Domain = "parlinfo.ch"

// DefaultLang is the language the bare domain falls back to.
const DefaultLang = "de"

// Langs are the interface languages, in the order the switcher shows them.
// Each is a top-level directory of the site. The bot posts in the first three;
// English is for readers of the site only, so no account has it.
var Langs = []string{"de", "fr", "it", "en"}

// repoURL is the one link every page carries, in the footer.
const repoURL = "https://github.com/SiiiTschiii/parlinfo"

// supportURLs is where readers can support the project, by language code: one
// Stripe payment link each, because a link's title and description exist in one
// language only. The locale parameter sets the language of the form around them,
// which would otherwise follow the browser. README.md has the English link too.
// The links take an amount of the supporter's choice, once, and offer TWINT:
// SupportHint says so, and has to change with them.
var supportURLs = map[string]string{
	"de": "https://buy.stripe.com/8x2dRacaE3iEbjLewX9fW00?locale=de",
	"fr": "https://buy.stripe.com/7sY5kE0rWdXi1Jb88z9fW01?locale=fr",
	"it": "https://buy.stripe.com/8x26oI1w08CYdrT74v9fW02?locale=it",
	"en": "https://buy.stripe.com/eVqeVedeI8CYcnPbkL9fW03?locale=en",
}

// The contact address, in two parts: the pages never carry it whole, so
// address harvesters scanning the HTML find nothing. A script in layout.html
// joins the parts into a mailto: link in the browser.
const (
	contactUser   = "chparlinfo"
	contactDomain = "proton.me"
)

// Account is one account on one platform.
type Account struct {
	Platform string // "Instagram": a proper name, the same in every language
	Lang     string // the language it posts in, "" when not tied to one
	Handle   string // what the account is called there
	URL      string
}

// Brand is one family of accounts, and one directory under each language:
// /de/zh/, /fr/ch/. The vote archive of a brand will live below it.
type Brand struct {
	Key      string // path segment and the code in the mark
	Name     string // the same in every language
	Mark     string // file under assets/
	Accounts []Account
}

// Langs are the languages the brand posts in, in the order of Langs.
func (b *Brand) Langs() []string {
	var out []string
	for _, l := range Langs {
		for _, a := range b.Accounts {
			if a.Lang == l {
				out = append(out, l)
				break
			}
		}
	}
	return out
}

// Brands lists every account the bot posts to. The URLs are those of the
// "Supported Platforms" table in README.md, which site_test.go holds this
// list against, plus the two LinkedIn Pages. A brand page shows one row per
// platform, in the order a platform first appears here.
var Brands = []Brand{
	{
		Key:  "zh",
		Name: "Züri Ratsinfo",
		Mark: "parlinfo-zh-mark.svg",
		Accounts: []Account{
			{"Instagram", "de", "@zueriratsinfo", "https://www.instagram.com/zueriratsinfo"},
			{"Facebook", "de", "ZueriRatsinfo", "https://www.facebook.com/people/ZueriRatsinfo/1063164230212573/"},
			{"X", "de", "@zuerichratsinfo", "https://x.com/zuerichratsinfo"},
			{"Bluesky", "de", "@zuerichratsinfo.bsky.social", "https://bsky.app/profile/zuerichratsinfo.bsky.social"},
			{"LinkedIn", "de", "Züri Ratsinfo", "https://www.linkedin.com/company/zueriratsinfo"},
		},
	},
	{
		Key:  "ch",
		Name: "CH Parl Info",
		Mark: "parlinfo-ch-mark.svg",
		Accounts: []Account{
			{"Instagram", "de", "@chparlinfo", "https://www.instagram.com/chparlinfo"},
			{"Instagram", "fr", "@chparlinfo_fr", "https://www.instagram.com/chparlinfo_fr"},
			{"Instagram", "it", "@chparlinfo_it", "https://www.instagram.com/chparlinfo_it"},
			{"Facebook", "de", "CH Parl Info", "https://www.facebook.com/profile.php?id=61595771216866"},
			{"Facebook", "fr", "CHparlinfo - Français", "https://www.facebook.com/share/1Jcks2Kb85/"},
			{"Facebook", "it", "CHparlinfo - Italiano", "https://www.facebook.com/share/19ubfSSmN2/"},
			{"X", "de", "@chparlinfo", "https://x.com/chparlinfo"},
			{"Bluesky", "de", "@chparlinfo.bsky.social", "https://bsky.app/profile/chparlinfo.bsky.social"},
			{"Bluesky", "fr", "@chparlinfo-fr.bsky.social", "https://bsky.app/profile/chparlinfo-fr.bsky.social"},
			{"Bluesky", "it", "@chparlinfo-it.bsky.social", "https://bsky.app/profile/chparlinfo-it.bsky.social"},
			{"LinkedIn", "", "CH Parl Info", "https://www.linkedin.com/company/chparlinfo"},
		},
	},
}

// Pillar is one of the two things the project is for.
type Pillar struct {
	Title string
	Text  string
}

// Text is the interface in one language. Vote content is not here: it exists
// only in the languages a body is posted in. site_test.go fails on an empty
// field, so a string added here cannot be forgotten in one language.
type Text struct {
	LangName    string // the language's own name, for the switcher and language chips
	Title       string // <title> of the landing page
	Description string // meta description
	Tagline     string
	Intro       string            // why the project exists, leading into the pillars
	Pillars     [2]Pillar         // participation and accountability, as in README.md
	Choose      string            // heading above the brand cards
	BrandPlace  map[string]string // by Brand.Key: whose parliaments a brand covers, the title of its card
	BrandBodies map[string]string // by Brand.Key: the parliaments themselves, below that
	Next        string            // the card asking which parliament should follow
	NextText    string            // examples, only ones OpenParlData has votes by member for; differs by language
	NextSubject string            // of the mail that card opens; one per language, so answers can be told apart
	BrandLead   map[string]string // by Brand.Key: what the accounts post, under a brand page's title
	BrandNote   map[string]string // by Brand.Key: only for brands posting in several languages
	Accounts    string            // heading of a brand page's list
	Support     string            // heading of the support box
	SupportText string
	SupportCTA  string // the button
	SupportHint string // under the button: how one can pay, and that the amount is open
	Feedback    string // link below that: opens the visitor's mail app
	Share       string // next to it: the device's share sheet, or copies the link
	ShareDone   string // replaces Share once the link is copied
	Contact     string // footer link that opens the visitor's mail app
	Overview    string // link back to the landing page
	Source      string // footer, before the repository link
	SwitchLabel string // aria-label of the language switcher
}

// Texts holds the interface by language code.
var Texts = map[string]Text{
	"de": {
		LangName:    "Deutsch",
		Title:       "parlinfo – Parlamentsentscheide auf Social Media",
		Description: "parlinfo bringt die Entscheide Schweizer Parlamente auf Social Media: für mehr Partizipation und Rechenschaft, dort wo die Menschen sind.", //nolint:misspell // German: "Partizipation"
		Tagline:     "Parlamentsentscheide, dort wo die Menschen sind.",
		Intro:       "parlinfo bringt die Entscheide Schweizer Parlamente auf Social Media, weil eine gesunde Demokratie auf zwei Dingen beruht, die leicht aus dem Blick geraten:",
		Pillars: [2]Pillar{
			{"Partizipation", "Mitverfolgen, ohne auf der Zuschauertribüne zu sitzen oder die Parlamentswebsite zu durchsuchen: Die Entscheide kommen zu den Bürgerinnen und Bürgern, nicht umgekehrt."}, //nolint:misspell // German: "Partizipation"
			{"Rechenschaft", "Worauf das Parlament seine Zeit verwendet: welche Vorstösse eingereicht werden und was aus ihnen wird. Denn mehr Vorstösse heisst noch nicht bessere Arbeit."},
		},
		Choose: "Parlamente",
		BrandPlace: map[string]string{
			"zh": "Stadt und Kanton Zürich",
			"ch": "Eidgenössisches Parlament",
		},
		BrandBodies: map[string]string{
			"zh": "Gemeinderat und Kantonsrat",
			"ch": "Nationalrat und Ständerat",
		},
		Next:        "Welches Parlament soll als Nächstes kommen?",
		NextText:    "Zum Beispiel Stadt Bern oder Basel-Stadt? Schreiben Sie uns.",
		NextSubject: "Nächstes Parlament für parlinfo",
		BrandLead: map[string]string{
			"zh": "Abstimmungen im Gemeinderat der Stadt Zürich und im Kantonsrat Zürich – als Posts auf Social Media, mit den Politikerinnen und Politikern markiert, die den Vorstoss verantworten.",
			"ch": "Abstimmungen im eidgenössischen Parlament (Nationalrat und Ständerat) – als Posts auf Social Media, mit den Politikerinnen und Politikern markiert, die den Vorstoss verantworten.",
		},
		BrandNote: map[string]string{
			"ch": "Die Beiträge erscheinen auf Deutsch, Französisch und Italienisch, je auf eigenen Accounts.",
		},
		Accounts:    "Accounts",
		Support:     "Damit alle sehen, was Parlamente entscheiden",
		SupportText: "parlinfo ist ein unabhängiges Projekt. Ihr Beitrag hilft, es zu betreiben und weiterzuentwickeln.",
		SupportCTA:  "Beitrag leisten",
		SupportHint: "TWINT oder Karte · einmalig · Betrag frei wählbar",
		Feedback:    "Idee oder Feedback",
		Share:       "Weiterempfehlen",
		ShareDone:   "Link kopiert",
		Contact:     "Kontakt",
		Overview:    "Übersicht",
		Source:      "Open Source auf",
		SwitchLabel: "Sprache",
	},
	"fr": {
		LangName:    "Français",
		Title:       "parlinfo – Les décisions des parlements sur les réseaux sociaux",
		Description: "parlinfo publie les décisions des parlements suisses sur les réseaux sociaux : pour plus de participation et de responsabilité, là où les gens se trouvent.",
		Tagline:     "Les décisions des parlements, là où les gens se trouvent.",
		Intro:       "parlinfo publie les décisions des parlements suisses sur les réseaux sociaux, parce qu’une démocratie saine repose sur deux choses que l’on perd facilement de vue :",
		Pillars: [2]Pillar{
			{"Participation", "Suivre sans s’asseoir à la tribune ni fouiller le site du parlement : les décisions viennent aux citoyennes et citoyens, et non l’inverse."},
			{"Responsabilité", "Ce à quoi le parlement consacre son temps : quelles interventions sont déposées et ce qu’il en advient. Car plus d’interventions ne veut pas dire meilleur travail."},
		},
		Choose: "Parlements",
		BrandPlace: map[string]string{
			"zh": "Ville et canton de Zurich",
			"ch": "Parlement fédéral",
		},
		BrandBodies: map[string]string{
			"zh": "Gemeinderat (parlement de la ville) et Kantonsrat (parlement cantonal)",
			"ch": "Conseil national et Conseil des États",
		},
		Next:        "Quel parlement devrait suivre ?",
		NextText:    "Par exemple Genève ou le Valais ? Écrivez-nous.", //nolint:misspell // French
		NextSubject: "Prochain parlement pour parlinfo",
		BrandLead: map[string]string{
			"zh": "Les votes du Gemeinderat de la ville de Zurich et du Kantonsrat zurichois – publiés sur les réseaux sociaux, en mentionnant les élu·e·s qui portent l’intervention.",
			"ch": "Les votes du Parlement fédéral (Conseil national et Conseil des États) – publiés sur les réseaux sociaux, en mentionnant les élu·e·s qui portent l’intervention.",
		},
		BrandNote: map[string]string{
			"ch": "Les publications paraissent en allemand, en français et en italien, chaque langue sur ses propres comptes.",
		},
		Accounts:    "Comptes",
		Support:     "Pour que chacun voie ce que décident les parlements",
		SupportText: "parlinfo est un projet indépendant. Votre contribution aide à le faire vivre et à le développer.",
		SupportCTA:  "Contribuer", //nolint:misspell // French
		SupportHint: "TWINT ou carte · paiement\u00a0unique · montant libre",
		Feedback:    "Idée ou remarque",
		Share:       "Partager",
		ShareDone:   "Lien copié",
		Contact:     "Contact",
		Overview:    "Aperçu",
		Source:      "Open source sur",
		SwitchLabel: "Langue",
	},
	"it": {
		LangName:    "Italiano",
		Title:       "parlinfo – Le decisioni dei parlamenti sui social media",
		Description: "parlinfo porta le decisioni dei parlamenti svizzeri sui social media: per più partecipazione e responsabilità, là dove si trovano le persone.",
		Tagline:     "Le decisioni dei parlamenti, là dove si trovano le persone.",
		Intro:       "parlinfo porta le decisioni dei parlamenti svizzeri sui social media, perché una democrazia sana poggia su due cose che si perdono facilmente di vista:",
		Pillars: [2]Pillar{
			{"Partecipazione", "Seguire senza sedersi in tribuna né cercare sul sito del parlamento: sono le decisioni ad arrivare alle cittadine e ai cittadini, non il contrario."},
			{"Responsabilità", "A cosa dedica il suo tempo il parlamento: quali atti parlamentari vengono presentati e che fine fanno. Perché più atti non significa lavoro migliore."},
		},
		Choose: "Parlamenti",
		BrandPlace: map[string]string{
			"zh": "Città e Cantone di Zurigo",
			"ch": "Parlamento federale",
		},
		BrandBodies: map[string]string{
			"zh": "Gemeinderat (parlamento cittadino) e Kantonsrat (parlamento cantonale)",
			"ch": "Consiglio nazionale e Consiglio degli Stati",
		},
		Next:        "Quale parlamento dovrebbe essere il prossimo?",
		NextText:    "Per esempio il Ticino? Scriveteci.",
		NextSubject: "Prossimo parlamento per parlinfo",
		BrandLead: map[string]string{
			"zh": "Le votazioni del Gemeinderat della città di Zurigo e del Kantonsrat zurighese – pubblicate sui social media, menzionando le e i politici che firmano l’atto parlamentare.",
			"ch": "Le votazioni del Parlamento federale (Consiglio nazionale e Consiglio degli Stati) – pubblicate sui social media, menzionando le e i politici che firmano l’atto parlamentare.",
		},
		BrandNote: map[string]string{
			"ch": "I post sono pubblicati in tedesco, francese e italiano, ogni lingua sui propri account.",
		},
		Accounts:    "Account",
		Support:     "Perché tutti vedano cosa decidono i parlamenti",
		SupportText: "parlinfo è un progetto indipendente. Il vostro contributo aiuta a mantenerlo e a svilupparlo.", //nolint:misspell // Italian: "contributo"
		SupportCTA:  "Contribuire",
		SupportHint: "TWINT o carta · una\u00a0tantum · importo libero",
		Feedback:    "Idee o commenti",
		Share:       "Condividere",
		ShareDone:   "Link copiato",
		Contact:     "Contatto",
		Overview:    "Panoramica",
		Source:      "Open source su",
		SwitchLabel: "Lingua",
	},
	"en": {
		LangName:    "English",
		Title:       "parlinfo – Parliament decisions on social media",
		Description: "parlinfo brings the decisions of Swiss parliaments to social media: for more participation and accountability, where people already are.",
		Tagline:     "Parliament decisions, where people already are.",
		Intro:       "parlinfo brings the decisions of Swiss parliaments to social media, because a healthy democracy rests on two things that are easily lost from view:",
		Pillars: [2]Pillar{
			{"Participation", "Following along without sitting in the public gallery or searching the parliament’s website: the decisions come to the people, not the other way round."},
			{"Accountability", "What parliament spends its time on: which proposals are submitted and what becomes of them. Because more proposals do not mean better work."},
		},
		Choose: "Parliaments",
		BrandPlace: map[string]string{
			"zh": "City and canton of Zurich",
			"ch": "Swiss Federal Parliament",
		},
		BrandBodies: map[string]string{
			"zh": "Gemeinderat (city parliament) and Kantonsrat (cantonal parliament)",
			"ch": "National Council and Council of States",
		},
		Next:        "Which parliament should come next?",
		NextText:    "The city of Bern or Geneva, for example? Write to us.",
		NextSubject: "Next parliament for parlinfo",
		BrandLead: map[string]string{
			"zh": "Votes in the parliaments of the city of Zurich (Gemeinderat) and the canton of Zurich (Kantonsrat) – as social media posts in German, tagging the politicians behind each proposal.",
			"ch": "Votes in the Swiss Federal Parliament (National Council and Council of States) – as social media posts, tagging the politicians behind each proposal.",
		},
		BrandNote: map[string]string{
			"ch": "The posts appear in German, French and Italian, each language on its own accounts. There are none in English.",
		},
		Accounts:    "Accounts",
		Support:     "So that everyone can see what parliaments decide",
		SupportText: "parlinfo is an independent project. Your contribution helps to run it and develop it further.",
		SupportCTA:  "Contribute",
		SupportHint: "TWINT or card · one-time · choose your amount",
		Feedback:    "Idea or feedback",
		Share:       "Share",
		ShareDone:   "Link copied",
		Contact:     "Contact",
		Overview:    "Overview",
		Source:      "Open source on",
		SwitchLabel: "Language",
	},
}
