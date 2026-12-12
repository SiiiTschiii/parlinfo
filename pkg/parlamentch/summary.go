package parlamentch

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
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

// Summary implements votes.SummarySource: what the group's business asks for
// or changes, quoted from its parlament.ch record in the post's language.
//
//   - A motion, a postulate, a parliamentary initiative or a Standesinitiative
//     asks for what its SubmittedText says, word for word. That text is the
//     demand itself, usually one to three sentences, and it is there from the
//     day the business is filed.
//   - A bill changes what the Federal Council's press release says, the first
//     section of InitialSituation ("Ausgangslage"). It is published with the
//     message, months before the chamber votes on it.
//   - A parliamentary initiative voted on as a draft law, at its
//     Gesamtabstimmung or Schlussabstimmung, gets both: what it asked for, and
//     the committee's press release presenting the draft that carries it out.
//     The draft is what the chamber voted on, and it is rarely the demand word
//     for word.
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
	return summaryOf(b, group), nil
}

// summaryOf builds the summary a business record supports, or nil.
func summaryOf(b summaryBusinessDTO, group []votes.Vote) *votes.Summary {
	asked := plainText(b.SubmittedText)
	var s *votes.Summary
	switch b.BusinessType {
	case businessTypeBill:
		source, change := pressRelease(b.InitialSituation, isGovernmentRelease)
		s = &votes.Summary{Kind: votes.SummaryBill, Change: change, Source: source}
	case 4: // Parlamentarische Initiative
		s = &votes.Summary{Kind: votes.SummaryInitiative, Asked: asked}
		if votesOnDraft(group) {
			if source, change := pressRelease(b.InitialSituation, isCommitteeRelease); change != "" {
				s = &votes.Summary{Kind: votes.SummaryImplemented, Asked: asked, Change: change, Source: source}
			}
		}
	case 5:
		s = &votes.Summary{Kind: votes.SummaryMotion, Asked: asked}
	case 6:
		s = &votes.Summary{Kind: votes.SummaryPostulate, Asked: asked}
	case 3:
		s = &votes.Summary{Kind: votes.SummaryCantonal, Asked: asked}
	default:
		return nil
	}
	if s.Validate() != nil {
		return nil
	}
	return s
}

// votesOnDraft reports whether the group votes on a drafted law: a
// Gesamtabstimmung or a Schlussabstimmung, rather than on whether to pursue the
// initiative at all.
func votesOnDraft(group []votes.Vote) bool {
	for _, v := range group {
		if isFinalVote(v.Subtitle) || isOverallVote(v.Subtitle) {
			return true
		}
	}
	return false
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

func isGovernmentRelease(heading string) bool {
	return isPressRelease(heading) && namesGovernment(heading)
}

func isCommitteeRelease(heading string) bool {
	return isPressRelease(heading) && !namesGovernment(heading)
}

// pressRelease returns the heading and the text of the first press release in
// InitialSituation that match accepts, or two empty strings.
//
// InitialSituation is a series of sections, each opened by an <h2> naming who
// published it and when: "Medienmitteilung des Bundesrates vom 05.06.2026".
// The first matching one is taken because it is the one that presents the
// draft. A committee's later releases report on its consultation ("Die
// Kommission hat Kenntnis genommen vom Vernehmlassungsbericht") rather than
// saying what the draft does; on 25.404 the last one said nothing else.
//
// A heading with no text continues the section before it: the service sets an
// empty <h2> between paragraphs of one release.
func pressRelease(h string, match func(string) bool) (string, string) {
	idx := reH2.FindAllStringSubmatchIndex(h, -1)
	for i := range idx {
		heading := plainText(h[idx[i][2]:idx[i][3]])
		heading = strings.TrimSuffix(heading, ".")
		if !match(heading) {
			continue
		}
		end := len(h)
		for j := i + 1; j < len(idx); j++ {
			if plainText(h[idx[j][2]:idx[j][3]]) != "" {
				end = idx[j][0]
				break
			}
		}
		if text := plainText(h[idx[i][1]:end]); text != "" {
			return heading, text
		}
	}
	return "", ""
}
