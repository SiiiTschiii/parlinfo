package openparldata

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

var _ votes.SummarySource = (*Client)(nil)

// The Kantonsrat's summary adapter: what a motion, a postulate or a
// parliamentary initiative asks for, quoted from the text it was filed with.
//
// OpenParlData serves every document of a Geschäft with the text of its PDF
// (/affairs/{id}/docs), and the filed text is one of them. Its name is no
// guide — "Motion_87-2026_…", "KR_…", "DP_…", "Postulat_3022026_…" — so it is
// recognised by what it says instead: a "KR-Nr." line with the business's
// number, then the kind of business as a heading. Every Vorstoss of the
// Kantonsrat is laid out the same way under it:
//
//	P O S T U L A T  von Thomas Forrer (Grüne, Erlenbach), …
//	Betreffend Strategie für die Beteiligung an der Schweizerischen Nationalbank
//	____________________________________________________________________
//	Der Regierungsrat wird beauftragt, …          ← the demand
//	Begründung:
//	…
//
// The demand is everything between the title and "Begründung". The title is
// matched against the business's own, letter by letter, rather than cut at
// the first blank line: a title that wraps often has one inside it, and some
// have none after them. A document that does not read this way gives no card
// rather than a guess — the card quotes, so a wrong cut would put words in
// the Kantonsrat's mouth.
//
// The rules were read off the 117 motions, postulates and parliamentary
// initiatives filed between November 2025 and December 2026, all of which they
// read. Einzelinitiativen and Behördeninitiativen get no card: what is on file
// when the Kantonsrat first votes on one is the letter it was sent as —
// scanned, in no fixed form, and for an Einzelinitiative under the sender's
// home address. Vorlagen are read by creditSummary.

// kantonsratBodyKey is the one body these rules were read off. The documents
// of other bodies OpenParlData serves are laid out their own way.
const kantonsratBodyKey = "ZH"

// kantonsratSite is where a card's reader finds the whole text.
const kantonsratSite = "kantonsrat.zh.ch"

// summaryKinds maps the Kantonsrat's names for a kind of business to the card
// it gets, and to the heading its filed text carries.
var summaryKinds = map[string]struct {
	kind    votes.SummaryKind
	heading string
}{
	"Motion":                      {votes.SummaryMotion, "Motion"},
	"Postulat":                    {votes.SummaryPostulate, "Postulat"},
	"Dringliches Postulat":        {votes.SummaryPostulate, "Postulat"},
	"Parlamentarische Initiative": {votes.SummaryInitiative, "Parlamentarische Initiative"},
}

// docDTO is one document of a Geschäft, with the text of its PDF.
type docDTO struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Date string `json:"date"`
	Text string `json:"text"`
}

type docsResponse struct {
	Data []docDTO `json:"data"`
}

// Summary implements votes.SummarySource for the Kantonsrat; for any other
// body it has nothing to say.
func (c *Client) Summary(group []votes.Vote) (*votes.Summary, error) {
	if c.bodyKey != kantonsratBodyKey || len(group) == 0 {
		return nil, nil
	}
	a := group[0].Affair
	if a.ID == "" || a.Number == "" || a.Title == "" {
		return nil, nil
	}
	k, ok := summaryKinds[a.Type]
	if !ok && a.Type != vorlageType {
		return nil, nil
	}
	docs, err := c.docs(a.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return creditSummary(docs, a.Number, latestDate(group)), nil
	}
	asked := filedDemand(docs, k.heading, a.Number, a.Title)
	if asked == "" {
		return nil, nil
	}
	return &votes.Summary{Kind: k.kind, Asked: asked, Site: kantonsratSite}, nil
}

// latestDate is the day of the group's last vote, or zero when none has one.
func latestDate(group []votes.Vote) time.Time {
	var last time.Time
	for _, v := range group {
		if v.Date.After(last) {
			last = v.Date
		}
	}
	return last
}

// docs fetches every document of a Geschäft, with the text of its PDF.
func (c *Client) docs(affairID string) ([]docDTO, error) {
	var resp docsResponse
	if err := c.get(fmt.Sprintf("/affairs/%s/docs", url.PathEscape(affairID)), url.Values{"limit": {"100"}}, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// filedDemand finds the text a business was filed with among its documents
// and returns its demand, or "".
//
// A business can carry its filed text more than once — the PDF as filed and a
// corrected version of it — and the earliest is the one filed. Only that one
// is read: a later document that parses where it does not is a corrected
// text or a debate's minutes, and the card would label it the filed text.
func filedDemand(docs []docDTO, heading, number, title string) string {
	head := headingPattern(heading)
	nr := regexp.MustCompile(`KR-Nr\.\s*` + regexp.QuoteMeta(number))
	var filed []docDTO
	for _, d := range docs {
		top := runePrefix(d.Text, 1500)
		if nr.MatchString(runePrefix(d.Text, 600)) && head.MatchString(top) {
			filed = append(filed, d)
		}
	}
	sort.SliceStable(filed, func(i, j int) bool {
		if filed[i].Date != filed[j].Date {
			return filed[i].Date < filed[j].Date
		}
		return filed[i].URL < filed[j].URL
	})
	if len(filed) == 0 {
		return ""
	}
	return demandOf(filed[0].Text, head, title)
}

var (
	// reConcerning opens the title line: "betreffend" or "Betreffend".
	reConcerning = regexp.MustCompile(`(?i)\n\s*betreffend\b`)
	// reReasons opens the reasons, which follow the demand on a line of
	// their own: "Begründung" or "Begründung:".
	reReasons = regexp.MustCompile(`\n\s*Begr[üu]ndung\s*:?\s*\n`)
	// reLead is what stands between the title and the demand: the rule
	// under the title, and a closing quote the business's title leaves off.
	reLead = regexp.MustCompile(`^[\s_.,:;“”"»’']+`)
)

// demandOf cuts the demand out of one filed text, or returns "".
func demandOf(text string, head *regexp.Regexp, title string) string {
	loc := head.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	rest := text[loc[1]:]
	c := reConcerning.FindStringIndex(rest)
	if c == nil {
		return ""
	}
	rest = rest[c[1]:]
	r := reReasons.FindStringIndex(rest)
	if r == nil {
		return ""
	}
	rest = rest[:r[0]]
	end := afterTitle(rest, title)
	if end < 0 {
		return ""
	}
	// The title ends its line, and the demand starts on a line of its own:
	// a business title that is only the start of the filed one would
	// otherwise leave the rest of the title at the head of the quote.
	lead := reLead.FindString(rest[end:])
	if !strings.Contains(lead, "\n") {
		return ""
	}
	return tidy(rest[end+len(lead):])
}

// headingPattern matches the heading a filed text gives its kind of business,
// at the start of a line: spaced out ("P O S T U L A T", "I N I T I AT I V E")
// in older filings, written plainly ("Postulat von") in newer ones, and after
// "Dringliches" or "D R I N G L I C H E S" for an urgent one.
func headingPattern(heading string) *regexp.Regexp {
	var words []string
	for _, w := range strings.Fields(heading) {
		words = append(words, spacedOut(w))
	}
	return regexp.MustCompile(`(?im)^[ \t]*(?:` + spacedOut("Dringliches") + `\s+)?` + strings.Join(words, `\s+`) + `\s`)
}

// spacedOut matches w with any whitespace between its letters, in any case.
func spacedOut(w string) string {
	var parts []string
	for _, r := range w {
		parts = append(parts, regexp.QuoteMeta(string(r)))
	}
	return strings.Join(parts, `\s*`)
}

// afterTitle returns the byte offset in text just past the business's title,
// or -1 when text does not begin with it.
//
// Only letters and digits are compared, case ignored: the PDF breaks a title
// across lines, hyphenates it and puts blank lines into it, and the
// business's own title leaves off a closing quote or adds a full stop.
func afterTitle(text, title string) int {
	want := []rune{}
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			want = append(want, unicode.ToLower(r))
		}
	}
	if len(want) == 0 {
		return -1
	}
	j := 0
	for i, r := range text {
		if j == len(want) {
			return i
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if unicode.ToLower(r) != want[j] {
			return -1
		}
		j++
	}
	if j == len(want) {
		return len(text)
	}
	return -1
}

var (
	// reLineBreakHyphen is a word the PDF broke at the end of a line.
	reLineBreakHyphen = regexp.MustCompile(`(\p{L})-[ \t]*\n\s*(\S+)`)
	// reFootnote is a footnote's number, set as a superscript the text
	// layer glues to the word before it: "Personen in Ausbildung1 gezielt".
	// Four letters at least, so "m2" and "CO2" are left alone.
	reFootnote = regexp.MustCompile(`(\p{L}{3}\p{Ll})\d{1,2}([\s.,;:!?)]|$)`)
	// rePageNumber is the number the PDF prints atop every page after the
	// first, on a line of its own: "- 2 -", or "– 2 –" in a Vorlage.
	rePageNumber = regexp.MustCompile(`(?m)^[ \t]*[-–][ \t]*\d+[ \t]*[-–][ \t]*$`)
	reSpace      = regexp.MustCompile(`\s+`)
	// thinSpaces are the narrow spaces a PDF sets in amounts and after
	// abbreviations ("Fr. 16 281 390", "Nr. 4960"). The card's fonts have no
	// glyph for them; a no-break space keeps both the look and the line.
	thinSpaces = strings.NewReplacer("\u2006", "\u00a0", "\u2009", "\u00a0", "\u202f", "\u00a0")
)

// keptHyphen lists the words after which a hyphen at a line's end is the
// author's, not the PDF's: "Bau- und Planungsrichtlinien".
var keptHyphen = map[string]bool{
	"und": true, "oder": true, "bis": true, "sowie": true,
	"bzw": true, "resp": true, "als": true, "noch": true, "wie": true,
}

// tidy turns the PDF's lines back into running text.
//
// Page numbers go, and so do footnote numbers glued to a word. Thin spaces
// become no-break spaces.
// A word broken at a line's end is joined again: "ergän-/zend" is
// "ergänzend". The hyphen stays where the next line starts with a capital,
// which is a compound ("J+S-/Beiträge"), or with a conjunction, which is an
// elision ("Grund- und").
func tidy(s string) string {
	s = rePageNumber.ReplaceAllString(s, "")
	s = reLineBreakHyphen.ReplaceAllStringFunc(s, func(m string) string {
		sm := reLineBreakHyphen.FindStringSubmatch(m)
		before, next := sm[1], sm[2]
		word := strings.TrimRight(strings.ToLower(next), ".,;:")
		first := []rune(next)[0]
		switch {
		case keptHyphen[word]:
			return before + "- " + next
		case unicode.IsLower(first):
			return before + next
		default:
			return before + "-" + next
		}
	})
	s = reFootnote.ReplaceAllString(s, "$1$2")
	s = thinSpaces.Replace(s)
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

// runePrefix returns at most n runes of s.
func runePrefix(s string, n int) string {
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}
