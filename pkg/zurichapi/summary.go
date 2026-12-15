package zurichapi

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The Gemeinderat's summary adapter: what a Postulat or a Motion asks for,
// quoted from the text it was filed with.
//
// The filed text PARIS keeps with the business is a scan: signed on paper,
// read back by OCR, and quoted from it a card would say "Det S.tadtratwird
// aufgefordert" and "aie Klientinnen una Klienten aer AOZ". The text is
// quoted instead from the protocol of the sitting the business was filed in,
// which reprints every new Vorstoss under "Eingänge" as typed — "An den
// nachfolgenden Texten werden keine sprachlichen Korrekturen vorgenommen" —
// numbered with the Beschluss number PARIS gives the business's "Eingang":
//
//	888. 2026/601
//	Postulat von Nina Eggenschwiler (SP), … vom 04.11.2026:   ← 11 pt, bold
//	Systematischere Erfassung und Auswertung der …
//	Von … ist am 4. November 2026 folgendes Postulat           ← 11 pt
//	eingereicht worden:
//	Der Stadtrat wird aufgefordert zu prüfen, …                ← 9.1 pt, the demand
//	Begründung:
//	…
//	Mitteilung an den Stadtrat
//
// The demand is the reprinted text up to "Begründung". An entry that does not
// read this way gives no card rather than a guess: the card quotes, so a
// wrong cut would put words in the Gemeinderat's mouth.
//
// A Weisung comes from the Stadtrat with a report rather than a demand, and
// its card quotes that: see weisung.go. Parliamentary initiatives and every
// other kind of business get no card: an initiative's filed text is the
// article it would enact.

var _ votes.SummarySource = (*Client)(nil)

// SitzungBaseURL is PARIS's index of the Gemeinderat's sittings.
const SitzungBaseURL = "https://www.gemeinderat-zuerich.ch/api/sitzung"

// DokumentBaseURL serves a PARIS document by its File ID.
const DokumentBaseURL = "https://www.gemeinderat-zuerich.ch/dokumente/"

// gemeinderatSite is where a card's reader finds the whole text.
const gemeinderatSite = "gemeinderat-zuerich.ch"

// summaryKinds maps a PARIS Geschäftsart to the card it gets.
var summaryKinds = map[string]votes.SummaryKind{
	"Postulat": votes.SummaryPostulate,
	"Motion":   votes.SummaryMotion,
}

// Summary implements votes.SummarySource.
func (c *Client) Summary(group []votes.Vote) (*votes.Summary, error) {
	if len(group) == 0 {
		return nil, nil
	}
	grNr := strings.TrimSpace(group[0].Affair.Number)
	g, err := c.fetchProcessGeschaeft(grNr)
	if err != nil || g == nil {
		return nil, err
	}
	if g.Art == "Weisung" {
		return c.weisungSummary(grNr, g.Steps)
	}
	kind, ok := summaryKinds[g.Art]
	if !ok {
		return nil, nil
	}
	day, nr := filing(g.Steps)
	if day == "" {
		return nil, nil
	}
	protocols, err := c.fetchProtocols(day)
	if err != nil {
		return nil, err
	}
	for _, fileID := range protocols {
		body, err := c.makeRequest(DokumentBaseURL + url.PathEscape(fileID))
		if err != nil {
			return nil, err
		}
		lines, err := protocolLines(body)
		if err != nil {
			return nil, err
		}
		if asked, found := filedDemand(lines, nr, grNr, g.Art); found {
			if asked == "" {
				return nil, nil
			}
			return &votes.Summary{
				Kind:            kind,
				Asked:           asked,
				Site:            gemeinderatSite,
				ChangeRequested: changeRequested(g.Steps, group[0].Date),
			}, nil
		}
	}
	return nil, nil
}

// filing returns the day a business was filed on, as "2006-01-02", and the
// Beschluss number the protocol of that sitting lists it under; "" for a
// business whose history records neither.
func filing(steps []processStep) (day, nr string) {
	for _, s := range steps {
		if !strings.HasPrefix(strings.TrimSpace(s.Name), "Eingang") {
			continue
		}
		start, n := strings.TrimSpace(s.Datum.Start), strings.TrimSpace(s.Beschlussnummer)
		if len(start) < 10 || n == "" {
			return "", ""
		}
		return start[:10], n
	}
	return "", ""
}

// changeRequested reports whether a change to the filed text was moved in a
// sitting before the one on day. The Gemeinderat then postpones the vote, and
// PARIS records the motion as "Textänderung, beantragt" within the week. A
// change moved and adopted on the night of the vote shows only in the result
// step, "Überweisung mit Textänderung", which PARIS enters about a week later:
// long after the bot has posted, so it is not looked for. A zero day says
// nothing about which sitting came first, and so reports false.
func changeRequested(steps []processStep, day time.Time) bool {
	if day.IsZero() {
		return false
	}
	vote := day.Format("2006-01-02")
	for _, s := range steps {
		start := strings.TrimSpace(s.Datum.Start)
		if strings.HasPrefix(strings.TrimSpace(s.Name), "Textänderung, beantragt") &&
			len(start) >= 10 && start[:10] < vote {
			return true
		}
	}
	return false
}

// reProtocolTitle is the title PARIS gives a sitting's protocol:
// "GR-Protokoll 20261104.020", and "… substanziell" for the one with the
// debate. Both reprint the filed texts.
var reProtocolTitle = regexp.MustCompile(`^GR-Protokoll \d{8}\.\d{3}( substanziell)?$`)

// fetchProtocols returns the File IDs of the protocols of every sitting held
// on day, the shorter one of each sitting first.
func (c *Client) fetchProtocols(day string) ([]string, error) {
	q := fmt.Sprintf(`sitzungsdatum_start >= "%s 00:00:00" and sitzungsdatum_start <= "%s 23:59:59"`, day, day)
	// Spelled with %20, as fetchProcessGeschaeft explains.
	q = strings.NewReplacer("+", "%20").Replace(url.QueryEscape(q))
	body, err := c.makeRequest(SitzungBaseURL + "/searchdetails/?q=" + q + "&l=de-CH")
	if err != nil {
		return nil, err
	}
	return parseProtocols(body)
}

func parseProtocols(body []byte) ([]string, error) {
	var resp struct {
		Hits []struct {
			Docs []parisDocument `xml:"Sitzung>Dokumente>Dokument"`
		} `xml:"Hit"`
	}
	if err := xml.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("zurichapi: decoding Sitzungen: %w", err)
	}
	var short, long []string
	for _, h := range resp.Hits {
		for _, d := range h.Docs {
			m := reProtocolTitle.FindStringSubmatch(strings.TrimSpace(d.Titel))
			if m == nil || d.File.ID == "" {
				continue
			}
			if m[1] == "" {
				short = append(short, d.File.ID)
			} else {
				long = append(long, d.File.ID)
			}
		}
	}
	return append(short, long...), nil
}

// reprintSize separates the texts a protocol reprints, set in 9.1 pt, from
// its own, set in 11 pt.
const reprintSize = 10.0

// superscriptSize is below any size a quoted text is set in. A line smaller
// than it is a raised "2" or a footnote's number that belongs inside the line
// beside it: read apart, "203 m²" would be quoted as "203 m".
const superscriptSize = 8.0

var (
	// reEntry opens a protocol entry: "888. 2026/601".
	reEntry = regexp.MustCompile(`^(\d+)\.\s+(\d{4}/\d+)$`)
	// reReasonsLine opens the reasons that follow a demand, alone on its line
	// or followed by their first words.
	reReasonsLine = regexp.MustCompile(`^Begr[üu]ndung\s*:?(\s|$)`)
)

// filedDemand finds the entry numbered nr for business grNr in a sitting's
// protocol and returns the demand it reprints. found reports whether the
// entry is in this protocol at all; the demand is "" where it is but does not
// read as a filed Postulat or Motion of kind art.
func filedDemand(lines []protocolLine, nr, grNr, art string) (demand string, found bool) {
	i := 0
	for ; i < len(lines); i++ {
		if m := reEntry.FindStringSubmatch(lines[i].text); m != nil && m[1] == nr && m[2] == grNr {
			break
		}
	}
	if i == len(lines) {
		return "", false
	}
	// The protocol's own lines: the business's heading, then the sentence
	// saying it was filed and as what.
	var intro []string
	for i++; i < len(lines) && lines[i].size >= reprintSize; i++ {
		if reEntry.MatchString(lines[i].text) {
			return "", true
		}
		intro = append(intro, lines[i].text)
	}
	if !filedAs(joinLines(intro), art) {
		return "", true
	}
	var text []string
	for ; i < len(lines); i++ {
		l := lines[i]
		if l.size >= reprintSize {
			// The reprint ended without reasons: no telling where the demand
			// stops.
			return "", true
		}
		if reReasonsLine.MatchString(l.text) {
			return joinLines(text), true
		}
		if l.unsure || l.size < superscriptSize {
			return "", true
		}
		text = append(text, l.text)
	}
	return "", true
}

// filedAs reports whether a protocol entry's own sentence says the business
// was filed as art: "… ist am 4. November 2026 folgendes Postulat eingereicht
// worden:", "folgende Motion", "folgendes dringliches Postulat".
func filedAs(intro, art string) bool {
	re := regexp.MustCompile(`folgende[s]?\s+(?:dringliche[s]?\s+)?` + regexp.QuoteMeta(art) + `\s+eingereicht\s+worden:$`)
	return re.MatchString(strings.TrimSpace(intro))
}

// keptHyphen lists the words after which a hyphen at a line's end is the
// author's, not the typesetter's: "Schutz- und Unterstützungsangebote".
var keptHyphen = map[string]bool{
	"und": true, "oder": true, "bis": true, "sowie": true,
	"bzw": true, "resp": true, "als": true, "noch": true, "wie": true,
}

// brokenWords are the words a line break can split before what reads as a
// conjunction: "so-/wie" is "sowie", not an elided "so-".
var brokenWords = map[string]bool{"sowie": true, "dennoch": true}

// reAcronymEnd is the end of a word part in capitals, "IT-" or "ÖV-": the
// author's hyphen, which a compound keeps before a lower-case word.
var reAcronymEnd = regexp.MustCompile(`\p{Lu}\p{Lu}-$`)

// reRangeEnd is a range broken after its dash: "2027–/2030".
var reRangeEnd = regexp.MustCompile(`\d–$`)

// joinLines sets a reprinted text's lines as running text.
//
// The protocol hyphenates: a line ending in a letter and "-" was broken
// there, and is joined again where the next line goes on in lower case
// ("syste-/matischer", "so-/wie"). Any other hyphen at a line's end is the
// author's and stays, with no space after it: before a capital it joins a
// compound ("Stadtrat-/Weisung"), after a digit a range ("2026-/2028"), after
// an acronym a compound in lower case ("IT-/gestützte"). Before a conjunction
// it is an elision, and the space stays too ("Beratungs-/und").
func joinLines(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			r := []rune(lines[i-1])
			next := []rune(l)[0]
			word := strings.TrimRight(strings.ToLower(strings.Fields(l)[0]), ".,;:")
			hyphen := len(r) >= 2 && r[len(r)-1] == '-' && !unicode.IsSpace(r[len(r)-2])
			part := ""
			if f := strings.Fields(lines[i-1]); len(f) > 0 {
				part = f[len(f)-1]
			}
			broken := brokenWords[strings.ToLower(strings.TrimSuffix(part, "-")+word)]
			switch {
			case hyphen && keptHyphen[word] && !broken:
				b.WriteByte(' ')
			case hyphen && reAcronymEnd.MatchString(part):
			case hyphen && unicode.IsLetter(r[len(r)-2]) && unicode.IsLower(next):
				s := strings.TrimSuffix(b.String(), "-")
				b.Reset()
				b.WriteString(s)
			case hyphen:
			case reRangeEnd.MatchString(lines[i-1]) && unicode.IsDigit(next):
			default:
				b.WriteByte(' ')
			}
		}
		b.WriteString(l)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
