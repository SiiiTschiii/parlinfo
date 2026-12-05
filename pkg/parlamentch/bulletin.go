package parlamentch

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The Amtliches Bulletin is the Nationalrat's verbatim record. The service
// publishes it as Transcript rows: one per speech, heading block or vote, each
// in the debate section (IdSubject) it belongs to and ordered within it by
// SortOrder. A vote's row carries its RegistrationNumber as VoteId and states
// the result in a fixed form:
//
//	Gesamtabstimmung - Vote sur l'ensemble
//	Für Annahme des Entwurfes ... 65 Stimmen
//	Dagegen ... 113 Stimmen
//	(7 Enthaltungen)
//
// The posts read three things from it that the Vote entity does not say:
// which decree a Gesamtabstimmung was on, when the business serves no bill
// titles (the budget businesses never do); the result counted for and against
// the bill, which is what a post states; and the section, which is the page a
// reader can open to see the votes in their debate.
//
// The rows are the same in every language's feed, German and French as
// printed; each feed is asked in its own language like every other request.
//
// The section exists only once the Parlamentsdienste have published the
// transcript, some hours after the vote. Until then every lookup finds no row.

// transcriptDTO is the part of a Transcript row the posts use. The service
// serves its Int64 keys as strings.
type transcriptDTO struct {
	IdSubject string  `json:"IdSubject"`
	VoteId    *string `json:"VoteId"`
	SortOrder int     `json:"SortOrder"`
	Text      *string `json:"Text"`
}

// bulletinEntry is what the Bulletin says about one vote. The zero value is a
// vote the Bulletin does not have yet.
type bulletinEntry struct {
	// subject is the debate section holding the vote; empty until published.
	subject string
	// heading is the decree last named before the vote, as printed in German
	// and in French. Empty when the section names none.
	heading map[votes.Language]string
	// forBill and against are the result as the Bulletin states it, for and
	// against adopting the bill; resultKnown says whether it states one.
	forBill, against int
	resultKnown      bool
}

// published reports whether the Bulletin has the vote at all.
func (b bulletinEntry) published() bool { return b.subject != "" }

// bulletinFor reads what the Bulletin says about the vote with this
// RegistrationNumber, once per run.
func (c *Client) bulletinFor(registration string) (bulletinEntry, error) {
	if b, ok := c.bulletins[registration]; ok {
		return b, nil
	}
	if _, err := strconv.ParseInt(registration, 10, 64); err != nil {
		return bulletinEntry{}, nil
	}

	var own []transcriptDTO
	if err := c.get("/Transcript", query{
		"$filter": fmt.Sprintf("Language eq '%s' and VoteId eq '%s'", c.odataLanguage(), registration),
		"$select": "IdSubject,VoteId,SortOrder,Text",
	}, &own); err != nil {
		return bulletinEntry{}, err
	}
	if len(own) == 0 || own[0].IdSubject == "" {
		c.bulletins[registration] = bulletinEntry{}
		return bulletinEntry{}, nil
	}
	row := own[0]
	b := bulletinEntry{subject: row.IdSubject}
	b.forBill, b.against, b.resultKnown = resultOf(deref(row.Text))

	// A Schlussabstimmung names its decree in its own row; a Gesamtabstimmung
	// follows the passage that read the decree out, somewhere above it.
	b.heading = decreeHeading(deref(row.Text))
	if b.heading == nil {
		var before []transcriptDTO
		if err := c.get("/Transcript", query{
			"$filter":  fmt.Sprintf("Language eq '%s' and IdSubject eq %s and SortOrder lt %d", c.odataLanguage(), row.IdSubject, row.SortOrder),
			"$orderby": "SortOrder desc",
			"$select":  "IdSubject,VoteId,SortOrder,Text",
		}, &before); err != nil {
			return bulletinEntry{}, err
		}
		// Sorted here too, so "the nearest heading above" does not rest on
		// the service honouring $orderby.
		sort.SliceStable(before, func(i, j int) bool { return before[i].SortOrder > before[j].SortOrder })
		for _, r := range before {
			if h := decreeHeading(deref(r.Text)); h != nil {
				b.heading = h
				break
			}
		}
	}
	c.bulletins[registration] = b
	return b, nil
}

// BulletinURL is the page of one debate section of the Amtliches Bulletin, in
// the post's language. The section's text is the Bulletin's own German and
// French under every language; only the page around it changes.
func BulletinURL(l votes.Language, subject string) string {
	return fmt.Sprintf("https://www.parlament.ch/%s/ratsbetrieb/amtliches-bulletin/amtliches-bulletin-die-verhandlungen?SubjectId=%s", urlLanguages[l.OrGerman()], subject)
}

var (
	paragraphRE = regexp.MustCompile(`(?s)<p>(.*?)</p>`)
	tagRE       = regexp.MustCompile(`<[^>]+>`)
	// markerRE matches the typesetting codes in the text: [GZ], [NB], [VS],
	// [NAM], and [PAGE 1234] where a page of the printed Bulletin breaks.
	markerRE = regexp.MustCompile(`\[[A-Z]+(?: \d+)?\]`)
	spaceRE  = regexp.MustCompile(`\s+`)

	// The decree headings, German and French. A heading is a bold paragraph,
	// numbered when the business holds several decrees, that names the act:
	// "1. Bundesbeschluss Ia über den Voranschlag für das Jahr 2027". The
	// French repeats it below, "1. Arrêté fédéral Ia concernant le budget …".
	// The last German alternative takes the acts named after their subject,
	// "Tierschutzgesetz", "Geschäftsreglement des Nationalrates".
	germanHeadingRE = regexp.MustCompile(`^(?:\d+\.\s*)?((?:Bundesbeschluss|Bundesgesetz|Verordnung der Bundesversammlung|Schweizerisches|Zivilgesetzbuch|Obligationenrecht|Strafgesetzbuch|Bundesverfassung|Geschäftsreglement|[A-ZÄÖÜ][a-zäöü]*gesetz)\b.*)$`)
	frenchHeadingRE = regexp.MustCompile(`^(?:\d+\.\s*)?((?:Arrêté fédéral|Loi fédérale|Ordonnance de l'Assemblée fédérale|Code civil|Code des obligations|Code pénal|Constitution fédérale|Règlement du Conseil national|Loi sur)\b.*)$`)

	forBillRE   = regexp.MustCompile(`^Für Annahme des Entwurfe?s \.\.\. (\d+) Stimmen?$`)
	againstRE   = regexp.MustCompile(`^Dagegen \.\.\. (\d+) Stimmen?$`)
	unanimousRE = regexp.MustCompile(`^\(Einstimmigkeit\)$`)
)

// paragraphs splits a row's text into its paragraphs as plain text, each with
// whether it was set in bold.
func paragraphs(text string) (out []struct {
	text string
	bold bool
}) {
	for _, m := range paragraphRE.FindAllStringSubmatch(text, -1) {
		plain := tagRE.ReplaceAllString(m[1], " ")
		plain = markerRE.ReplaceAllString(plain, " ")
		plain = strings.TrimSpace(spaceRE.ReplaceAllString(html.UnescapeString(plain), " "))
		out = append(out, struct {
			text string
			bold bool
		}{plain, strings.Contains(m[1], "<b>")})
	}
	return out
}

// decreeHeading returns the last decree heading in a row's text, in German and
// in French, or nil when the row names none. The French is the one printed
// after that German heading and before the next.
func decreeHeading(text string) map[votes.Language]string {
	var german, french string
	for _, p := range paragraphs(text) {
		if !p.bold {
			continue
		}
		if m := germanHeadingRE.FindStringSubmatch(p.text); m != nil {
			german, french = m[1], ""
			continue
		}
		if m := frenchHeadingRE.FindStringSubmatch(p.text); m != nil && german != "" && french == "" {
			french = m[1]
		}
	}
	if german == "" {
		return nil
	}
	h := map[votes.Language]string{votes.German: german}
	if french != "" {
		h[votes.French] = french
	}
	return h
}

// resultOf reads a vote row's result, for and against the bill. ok is false
// for a row that states none in that form: a vote between two proposals
// rather than on a bill.
func resultOf(text string) (forBill, against int, ok bool) {
	haveFor, haveAgainst := false, false
	for _, p := range paragraphs(text) {
		switch {
		case forBillRE.MatchString(p.text):
			forBill, _ = strconv.Atoi(forBillRE.FindStringSubmatch(p.text)[1])
			haveFor = true
		case againstRE.MatchString(p.text):
			against, _ = strconv.Atoi(againstRE.FindStringSubmatch(p.text)[1])
			haveAgainst = true
		case unanimousRE.MatchString(p.text) && !haveAgainst:
			against, haveAgainst = 0, true
		}
	}
	return forBill, against, haveFor && haveAgainst
}
