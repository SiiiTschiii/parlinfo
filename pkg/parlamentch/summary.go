package parlamentch

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

var _ votes.SummarySource = (*Client)(nil)

// summaryBusinessDTO is the part of a Business that says what it asks for or
// changes. Both texts are HTML, in the language the Business was asked for.
type summaryBusinessDTO struct {
	BusinessType     int    `json:"BusinessType"`
	SubmittedText    string `json:"SubmittedText"`
	InitialSituation string `json:"InitialSituation"`
}

// businessTypeBill is the BusinessType code of a Geschäft des Bundesrates.
const businessTypeBill = 1

// site is where a card's reader finds the whole text of a business.
const site = "parlament.ch"

// Summary implements votes.SummarySource: what the group's business asks for
// or changes, quoted from its parlament.ch record in the post's language.
//
//   - A motion, a postulate, a parliamentary initiative or a Standesinitiative
//     asks for what its SubmittedText says, word for word. That text is the
//     demand itself, usually one to three sentences, and it is there from the
//     day the business is filed.
//     A parliamentary initiative keeps that text at its Gesamtabstimmung and
//     Schlussabstimmung too: the committee's press releases on its draft
//     report on the committee's work rather than on what the draft does.
//   - A bill is about what the lead of the Federal Council's press release
//     says, the first section of InitialSituation ("Ausgangslage"), once the
//     sentences about procedure are gone (lead). It is published with the
//     message, months before the chamber votes on it.
//
// Interpellations and other types get no summary: their SubmittedText is a
// list of questions, not a demand a vote decided. Neither does a business
// whose text is missing, which happens for the first days after one is filed
// in a language the parliament translates later. The post then goes out
// without the card, as it did before the card existed.
func (c *Client) Summary(group []votes.Vote) (*votes.Summary, error) {
	if len(group) == 0 {
		return nil, nil
	}
	id, err := strconv.ParseInt(group[0].Affair.ID, 10, 64)
	if err != nil {
		return nil, nil
	}
	var b summaryBusinessDTO
	if err := c.getOne(fmt.Sprintf("/Business(ID=%d,Language='%s')", id, c.odataLanguage()), query{
		"$select": "BusinessType,SubmittedText,InitialSituation",
	}, &b); err != nil {
		return nil, err
	}
	return summaryOf(b), nil
}

// summaryOf builds the summary a business record supports, or nil.
func summaryOf(b summaryBusinessDTO) *votes.Summary {
	asked := plainText(b.SubmittedText)
	var s *votes.Summary
	switch b.BusinessType {
	case businessTypeBill:
		source, section := governmentRelease(b.InitialSituation)
		s = &votes.Summary{Kind: votes.SummaryBill, Change: lead(section), Source: source}
	case 4: // Parlamentarische Initiative
		s = &votes.Summary{Kind: votes.SummaryInitiative, Asked: asked}
	case 5:
		s = &votes.Summary{Kind: votes.SummaryMotion, Asked: asked}
	case 6:
		s = &votes.Summary{Kind: votes.SummaryPostulate, Asked: asked}
	case 3:
		s = &votes.Summary{Kind: votes.SummaryCantonal, Asked: asked}
	default:
		return nil
	}
	s.Site = site
	if s.Validate() != nil {
		return nil
	}
	return s
}

var (
	reH2       = regexp.MustCompile(`(?is)<h2[^>]*>(.*?)</h2>`)
	reBlockEnd = regexp.MustCompile(`(?i)</p>|</li>|<br\s*/?>`)
	reTag      = regexp.MustCompile(`<[^>]+>`)
	reSpace    = regexp.MustCompile(`\s+`)
	reParenPad = regexp.MustCompile(`\(\s+|\s+\)`)
	// noStop ends a block that needs no full stop added: a sentence end, or
	// a comma or semicolon where a list of clauses runs on into the next one.
	noStop = ".!?:;,»\"…"
)

// glyphs replaces the characters the press releases use that the card's font
// has no glyph for, or that \s does not count as space: the non-breaking
// hyphen of "EFTA‑Staaten" drew as a box. &nbsp; and the narrow space French
// sets before a colon become plain spaces; a soft hyphen goes.
var glyphs = strings.NewReplacer("\u00a0", " ", "\u202f", " ", "\u2009", " ", "\u2011", "-", "\u2010", "-", "\u00ad", "")

// plainText turns a field's HTML into one line of text. Paragraphs and list
// items that end without a full stop get one, so a headline and the paragraph
// after it read as two sentences rather than one run together.
func plainText(h string) string {
	var parts []string
	for _, block := range reBlockEnd.Split(h, -1) {
		t := glyphs.Replace(html.UnescapeString(reTag.ReplaceAllString(block, " ")))
		t = strings.TrimSpace(reSpace.ReplaceAllString(t, " "))
		if t == "" {
			continue
		}
		if last, _ := utf8.DecodeLastRuneInString(t); !strings.ContainsRune(noStop, last) {
			t += "."
		}
		parts = append(parts, t)
	}
	// A link inside brackets leaves "( 23.439 )" once its tags are gone.
	return reParenPad.ReplaceAllStringFunc(strings.Join(parts, " "), strings.TrimSpace)
}

// pressReleaseWords open a press release's heading in the three languages.
var pressReleaseWords = []string{"medienmitteilung", "communiqué de presse", "comunicato stampa"}

// governmentWords name the Federal Council in a heading.
var governmentWords = []string{"bundesrat", "conseil fédéral", "consiglio federale"}

func isPressRelease(heading string) bool {
	h := strings.ToLower(heading)
	for _, w := range pressReleaseWords {
		if strings.HasPrefix(h, w) {
			return true
		}
	}
	return false
}

func namesGovernment(heading string) bool {
	h := strings.ToLower(heading)
	for _, w := range governmentWords {
		if strings.Contains(h, w) {
			return true
		}
	}
	return false
}

// governmentRelease returns the heading and the HTML of the Federal
// Council's first press release in InitialSituation, or two empty strings.
//
// InitialSituation is a series of sections, each opened by an <h2> naming who
// published it and when: "Medienmitteilung des Bundesrates vom 05.06.2026".
// The first is the one published with the message, presenting the bill.
//
// A heading with no text continues the section before it: the service sets an
// empty <h2> between paragraphs of one release.
func governmentRelease(h string) (string, string) {
	idx := reH2.FindAllStringSubmatchIndex(h, -1)
	for i := range idx {
		heading := plainText(h[idx[i][2]:idx[i][3]])
		heading = strings.TrimSuffix(heading, ".")
		if !isPressRelease(heading) || !namesGovernment(heading) {
			continue
		}
		end := len(h)
		for j := i + 1; j < len(idx); j++ {
			if plainText(h[idx[j][2]:idx[j][3]]) != "" {
				end = idx[j][0]
				break
			}
		}
		if section := h[idx[i][1]:end]; plainText(section) != "" {
			return heading, section
		}
	}
	return "", ""
}

// leadMin is the shortest lead worth a card, in bytes, once its procedural
// sentences are gone.
const leadMin = 100

// leadParagraphs is how many paragraphs under the title lead may look at
// for one with substance left once the procedure is gone.
const leadParagraphs = 3

var (
	reParagraph = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	reBoldOnly  = regexp.MustCompile(`(?is)^\s*<(strong|b)>.*</(strong|b)>\s*$`)
	// reProcedure matches a sentence about how a bill came about, where to
	// read it or what the Federal Council thinks of it, rather than what it
	// does: the message adopted at a sitting, the consultation, a popular
	// initiative filed, a recommendation, an opinion, a publication.
	reProcedure = regexp.MustCompile(`(?i)` + strings.Join([]string{
		startsWord(`botschaft|entwurf|message|messaggio`) + `.*` + startsWord(`verabschiedet|überwiesen|zuhanden|adopté|approuvé|transmis|adottato|approvato|licenziato`),
		startsWord(`verabschiedet|adopté|approuvé|adottato|approvato`) + `.*` + startsWord(`botschaft|message|messaggio`),
		`(an|in) seiner sitzung vom|lors de sa séance|nella seduta`,
		startsWord(`vernehmlassung|consultation|consultazione`),
		`bekannt gegeben|reso noto|` + startsWord(`eingereicht|déposé|depositat`),
		startsWord(`aufgeschaltet|erscheint|webseite|website|en ligne|site internet|paraîtra`) + `|www\.|` + wholeWord(`sito`),
		wholeWord(`abzulehnen|zur ablehnung|ablehnung der|anzunehmen|zur annahme|rejeter|respingere|accettare`),
		`aus sicht des bundesrates|selon le conseil fédéral|secondo il consiglio federale|à son avis|a suo avviso|` + wholeWord(`betont|souligne|sottolinea|estime|ritiene`),
	}, "|"))
)

// startsWord matches one of the alternatives in alts at the start of a word,
// and wholeWord as a whole word. RE2's \b knows only ASCII letters, so it
// finds no boundary after "adopté" or before "überwiesen".
func startsWord(alts string) string { return `(?:^|[^\p{L}\p{N}])(?:` + alts + `)` }

func wholeWord(alts string) string { return startsWord(alts) + `(?:[^\p{L}\p{N}]|$)` }

// lead is what a Federal Council press release says a bill is about: the
// lead paragraph under the bold title, without its sentences about procedure
// or opinion (reProcedure). A lead that is nothing but those gives way to the
// next paragraph, up to leadParagraphs. Empty when none has leadMin left: the
// card is better left out than filled with procedure.
//
// The lead is a quote, so every omission is marked with votes.Omission, as in a
// newspaper: before it when the release says something first (beyond the
// title), between sentences where one was dropped, and after it when the
// release goes on.
func lead(section string) string {
	paragraphs, skipped := 0, false
	for _, m := range reParagraph.FindAllStringSubmatchIndex(section, -1) {
		inner := section[m[2]:m[3]]
		text := plainText(inner)
		if text == "" || text == "." {
			continue
		}
		paragraphs++
		if paragraphs == 1 && reBoldOnly.MatchString(inner) {
			continue // the release's own title
		}
		if paragraphs > leadParagraphs+1 {
			return ""
		}
		var parts, kept []string
		gap := skipped
		for _, sentence := range sentences(text) {
			if reProcedure.MatchString(sentence) {
				gap = true
				continue
			}
			if gap {
				parts = append(parts, votes.Omission)
				gap = false
			}
			parts = append(parts, sentence)
			kept = append(kept, sentence)
		}
		if len(strings.Join(kept, " ")) < leadMin {
			skipped = true
			continue
		}
		if gap || plainText(section[m[1]:]) != "" {
			parts = append(parts, votes.Omission)
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// sentences splits text after a full stop, a question or an exclamation mark
// that a space and a capital letter or a quotation mark follow. A full stop
// after a number of one or two digits is a date or an ordinal ("am 25.
// Februar", "die 1. Säule"), and one after an abbreviation ("ff. WFG",
// "z.B. Spitäler") ends no sentence either.
func sentences(text string) []string {
	var out []string
	runes := []rune(text)
	start := 0
	for i := 0; i+2 < len(runes); i++ {
		if !strings.ContainsRune(".!?", runes[i]) || runes[i+1] != ' ' || !unicode.IsUpper(runes[i+2]) && runes[i+2] != '«' {
			continue
		}
		if runes[i] == '.' && (shortNumberBefore(runes, i) || abbreviationBefore(runes, i)) {
			continue
		}
		out = append(out, string(runes[start:i+1]))
		start = i + 2
	}
	return append(out, string(runes[start:]))
}

// shortNumberBefore reports whether runes[:i] ends in a number of one or two
// digits standing alone.
func shortNumberBefore(runes []rune, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && unicode.IsDigit(runes[j]); j-- {
		n++
	}
	if n == 0 || n > 2 {
		return false
	}
	return i-n == 0 || !unicode.IsLetter(runes[i-n-1]) && !unicode.IsDigit(runes[i-n-1])
}

// abbreviations are the abbreviations a full stop ends without ending the
// sentence, in lower case and without their full stop. Only known ones count:
// "vor." and "loi." end sentences, and are just as short.
var abbreviations = map[string]bool{
	"abs": true, "art": true, "bst": true, "bzw": true, "ca": true, "evtl": true, "exkl": true,
	"f": true, "ff": true, "gem": true, "inkl": true, "lit": true, "nr": true, "resp": true,
	"sog": true, "usw": true, "vgl": true, "ziff": true,
	"al": true, "cf": true, "env": true, "etc": true, "cpv": true, "cfr": true, "ecc": true,
}

// abbreviationBefore reports whether the word ending at runes[i], a full
// stop, is an abbreviation: a known one (abbreviations), or one of letters
// in groups of one or two with full stops between them ("z.B.", "d.h.",
// "i.d.R."). A date ("05.06.2026.") is neither.
func abbreviationBefore(runes []rune, i int) bool {
	j := i
	for j > 0 && runes[j-1] != ' ' {
		j--
	}
	word := strings.ToLower(string(runes[j:i]))
	if abbreviations[word] {
		return true
	}
	parts := strings.Split(word, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		n := utf8.RuneCountInString(part)
		if n == 0 || n > 2 || strings.IndexFunc(part, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 {
			return false
		}
	}
	return true
}
