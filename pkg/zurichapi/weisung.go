package zurichapi

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// What a Weisung is about, quoted from the Weisung itself: the report the
// Stadtrat submits a business to the Gemeinderat with, typed, and attached to
// the business in PARIS as "2026_0254 Weisung".
//
//	Weisung des Stadtrats an den Gemeinderat      ← 14 pt, bold
//	vom 3. Juni 2026
//	GR Nr. 2026/254
//	Finanzverwaltung, Tertialbericht I/2026 …     ← the title
//	1. Zweck der Vorlage
//	Gestützt auf Art. 8 …                         ← 11 pt, the purpose
//	2. Ausgangslage
//	…
//	Dem Gemeinderat wird beantragt:
//	1. Für … werden neue Ausgaben bewilligt.      ← the motion
//	Die Berichterstattung im Gemeinderat ist dem Vorsteher …
//	Im Namen des Stadtrats
//
// Seven Weisungen in ten open with a section on their purpose, written to say
// what the business is about; the card quotes it whole. Of the others, and of
// a section that does not read as plain text — it holds a table, a footnote
// or a raised digit — the card quotes the motion. A motion that only takes
// note of a report and writes off the Vorstoss it answers decides nothing the
// title does not say, and gets no card.

const (
	weisungHead = "Weisung des Stadtrats an den Gemeinderat"
	// weisungMinSize is just under the 11 pt a Weisung's text is set in.
	// Tables, captions, footnotes and the Vorstösse it reprints are smaller.
	weisungMinSize = 10.5
)

var (
	reWeisungDate = regexp.MustCompile(`^vom (\d{1,2}\. \p{L}+ \d{4})$`)
	// rePageNumber is a Weisung's page number, "2/5", which its pages after
	// the first set where the text is.
	rePageNumber = regexp.MustCompile(`^\d+/\d+$`)
	// rePurpose heads the section on the purpose: "1. Zweck der Vorlage",
	// "1. Zweck des Antrags", "I. Zweck der Vorlage und Zusammenfassung". One
	// headed "Ausgangslage und Zweck der Vorlage" opens with the background,
	// and is not taken; nor is one numbered without a full stop, whose next
	// heading, "2 Ausgangslage", reads like a line of text that starts with an
	// amount, "2 Millionen Franken".
	rePurpose = regexp.MustCompile(`^(1|I)\. Zwecke?(?: (?:der|des|dieser) \p{L}+)?(?: und Zusammenfassung)?$`)
	// reListOne opens a numbered list, whose "2." would pass for a heading.
	reListOne = regexp.MustCompile(`^1\. \D`)
	// reMonth follows a day a line break puts at a line's start: "2. Juli".
	reMonth = regexp.MustCompile(`^(?:Januar|Februar|März|April|Mai|Juni|Juli|August|September|Oktober|November|Dezember)\b`)
	// reItem opens a numbered decision of a motion.
	reItem = regexp.MustCompile(`^(?:\d+|[A-Z])\. `)
	// reNoted is a decision that takes note of a report or writes a Vorstoss
	// off.
	reNoted = regexp.MustCompile(`(?:Kenntnis genommen|abgeschrieben)\.$`)
)

// weisungSummary is the card for a Weisung, or nil.
func (c *Client) weisungSummary(grNr string, steps []processStep) (*votes.Summary, error) {
	fileID := weisungFile(grNr, steps)
	if fileID == "" {
		return nil, nil
	}
	body, err := c.makeRequest(DokumentBaseURL + url.PathEscape(fileID))
	if err != nil {
		return nil, err
	}
	lines, err := protocolLines(body)
	if err != nil {
		return nil, err
	}
	date := weisungDate(lines, grNr)
	if date == "" {
		return nil, nil
	}
	quote := purposeOf(lines)
	if quote == "" {
		quote = motionOf(lines)
	}
	if quote == "" {
		return nil, nil
	}
	return &votes.Summary{
		Kind:   votes.SummaryBill,
		Change: quote,
		Source: "Weisung des Stadtrats vom " + date,
		Site:   gemeinderatSite,
	}, nil
}

// weisungFile returns the File ID of the Weisung among a business's documents:
// for 2026/254 the one titled "2026_0254 Weisung", and none of its "Beilage"s.
func weisungFile(grNr string, steps []processStep) string {
	year, nr, ok := strings.Cut(grNr, "/")
	if !ok {
		return ""
	}
	title := regexp.MustCompile(`^` + regexp.QuoteMeta(year) + `_0*` + regexp.QuoteMeta(nr) + ` Weisung$`)
	for _, s := range steps {
		for _, d := range s.Docs {
			if title.MatchString(strings.TrimSpace(d.Titel)) {
				return d.File.ID
			}
		}
	}
	return ""
}

// weisungDate returns the day the Stadtrat submitted the Weisung, as its head
// prints it, or "" for a document that is not the Weisung on grNr.
func weisungDate(lines []protocolLine, grNr string) string {
	if len(lines) < 3 || lines[0].text != weisungHead || lines[2].text != "GR Nr. "+grNr {
		return ""
	}
	if m := reWeisungDate.FindStringSubmatch(lines[1].text); m != nil {
		return m[1]
	}
	return ""
}

// purposeOf quotes a Weisung's section on its purpose, or returns "" where it
// has none or none that can be quoted whole.
func purposeOf(lines []protocolLine) string {
	var next *regexp.Regexp
	var text []string
	for _, l := range lines {
		if next == nil {
			if m := rePurpose.FindStringSubmatch(l.text); m != nil {
				next = regexp.MustCompile(`^` + map[string]string{"1": "2", "I": "II"}[m[1]] + `\. (\p{Lu}.*)$`)
			}
			continue
		}
		if rePageNumber.MatchString(l.text) {
			continue
		}
		if m := next.FindStringSubmatch(l.text); m != nil && !reMonth.MatchString(m[1]) {
			return wholeQuote(text)
		}
		if l.unsure || l.size < weisungMinSize || reListOne.MatchString(l.text) && !reMonth.MatchString(l.text[3:]) {
			return ""
		}
		text = append(text, l.text)
	}
	return ""
}

// motionOf quotes what a Weisung asks the Gemeinderat to decide, or returns ""
// where it only takes note of a report and writes off a Vorstoss.
func motionOf(lines []protocolLine) string {
	i := 0
	for ; i < len(lines) && lines[i].text != "Dem Gemeinderat wird beantragt:"; i++ {
	}
	if i == len(lines) {
		return ""
	}
	var text []string
	for _, l := range lines[i+1:] {
		if rePageNumber.MatchString(l.text) {
			continue
		}
		// Who reports on the business in the Gemeinderat, and the signatures,
		// end every motion.
		if strings.HasPrefix(l.text, "Die Berichterstattung im") || l.text == "Im Namen des Stadtrats" {
			if onlyNotes(text) {
				return ""
			}
			return wholeQuote(text)
		}
		if l.unsure || l.size < weisungMinSize {
			return ""
		}
		text = append(text, l.text)
	}
	return ""
}

// onlyNotes reports whether every decision of a motion takes note of a report
// or writes off a Vorstoss.
func onlyNotes(text []string) bool {
	var items [][]string
	for _, l := range text {
		if strings.HasSuffix(l, "des Referendums:") {
			continue
		}
		if len(items) == 0 || reItem.MatchString(l) && !reMonth.MatchString(l[strings.Index(l, " ")+1:]) {
			items = append(items, nil)
		}
		items[len(items)-1] = append(items[len(items)-1], l)
	}
	for _, it := range items {
		if !reNoted.MatchString(joinLines(it)) {
			return false
		}
	}
	return true
}

// wholeQuote joins a quote's lines, or returns "" for one that does not end
// where a text does: the cut fell inside a sentence.
func wholeQuote(text []string) string {
	q := joinLines(text)
	if !strings.HasSuffix(q, ".") && !strings.HasSuffix(q, ".)") {
		return ""
	}
	return q
}
