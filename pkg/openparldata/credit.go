package openparldata

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// The Kantonsrat's summary adapter for a Vorlage that grants money: a credit,
// a contribution or a state subsidy, quoted from the decision the Kantonsrat
// is asked to take.
//
// Every Vorlage opens with that decision — "Der Kantonsrat, […] beschliesst:"
// and its numbered clauses — first in the government's motion and, once a
// committee has dealt with it, again in the committee's:
//
//	Antrag der Kommission für Staat und Gemeinden* vom 26. Juni 2026
//	6082 a
//	Beschluss des Kantonsrates über die Bewilligung eines Objektkredits …
//	Der Kantonsrat, … beschliesst:
//	I. Für einen Beitrag an den Kanton Jura … wird ein Objektkredit von
//	   Fr. 16 281 390 zulasten der Erfolgsrechnung … bewilligt.     ← the quote
//	II. Dieser Beschluss untersteht dem fakultativen Referendum.
//	Minderheitsantrag …
//
// For a credit, clause I says in one sentence who gets how much for what,
// which is what the card is for. Its first sentence is quoted, and marked as
// cut (votes.Omission) when the decision goes on beyond the referendum, the
// publication and who is notified. A minority's own clauses count as going
// on: the mark is then one too many, never one too few. The latest of the two motions is quoted: the
// committee can change the amount, and the Kantonsrat votes on the
// committee's text. Latest as of the vote: a motion filed after it was not
// what the vote was on, and a card for an older vote never quotes one.
//
// Other Vorlagen get no card. A law's clause I is the law's text, which runs
// to pages; a report's or an election's says only that it "wird genehmigt",
// which the title already says. The rules were read off the 250 Vorlagen
// begun between 2023 and December 2026, of which they quote the 44 credits and
// contributions.

// vorlageType is the Kantonsrat's name for a business the government submits.
const vorlageType = "Vorlage"

// maxCreditQuote is the longest clause the card quotes, in bytes. The longest
// of the 44 is 434; one far beyond it is not a single grant.
const maxCreditQuote = 700

var (
	// reMotionHead opens a motion: whose, and from when. A page number can
	// stand above it. The committee's name carries a footnote mark, and its
	// date can go to the next line.
	reMotionHead = regexp.MustCompile(`^\s*(?:\d+\s*\n\s*)?(Antrag (?:des Regierungsrates|der [^\n*]*?[Kk]ommission[^\n*]*?))\*?\s+vom\s+(\d{1,2}\.[\s\x{a0}\x{2006}\x{2009}\x{202f}]*\p{L}+\s+\d{4})`)
	// reResolves opens the decision.
	reResolves = regexp.MustCompile(`beschliesst:`)
	// reClauseOne opens its first clause, numbered "I." or, in a few
	// decisions, "1.".
	reClauseOne = regexp.MustCompile(`\n[ \t\x{a0}]*(I|1)\.[ \t\x{a0}]+`)
	// reClauseTwo opens the clause after it: "II.", or "2." after a "1.". A
	// date a line break puts at a line's start ("2. Juli") cuts clause I
	// short, before its verb, and so gives no card rather than a wrong one.
	reClauseTwo       = regexp.MustCompile(`\n[ \t\x{a0}]*II\.[ \t\x{a0}]+`)
	reClauseTwoArabic = regexp.MustCompile(`\n[ \t\x{a0}]*(?:II|2)\.[ \t\x{a0}]+`)
	// reDecisionEnd ends the decision: a minority's motion, the committee's
	// footnote or the government's report.
	reDecisionEnd = regexp.MustCompile(`\n\s*(?:Minderheitsantrag|\*|Bericht\s*\n)`)
	// reReportStart ends the motion's decisions, the minorities' included:
	// the government's report, under "Bericht" or straight under its first
	// heading ("A. Ausgangslage", "1. Ausgangslage"). A committee's motion
	// has none, and its footnote can fall between two clauses at a page
	// break, so the footnote does not end them.
	reReportStart = regexp.MustCompile(`\n\s*(?:Bericht\s*\n|(?:A|1)\.[ \t\x{a0}]+\p{Lu}[^\n]*\n)`)
	// reLaterClause is a clause after the first, and its first words; in
	// Arabic numerals too where the first is "1.". The report's own headings
	// are past reReportStart.
	reLaterClause       = regexp.MustCompile(`\n[ \t\x{a0}]*(?:II|III|IV|V|VI|VII|VIII|IX|X)\.[ \t\x{a0}]+([^\n]*)`)
	reLaterClauseArabic = regexp.MustCompile(`\n[ \t\x{a0}]*(?:II|III|IV|V|VI|VII|VIII|IX|X|[2-9])\.[ \t\x{a0}]+([^\n]*)`)
	// reFormalClause is a clause every decision ends with: the referendum,
	// publication and who is notified. Leaving one out needs no mark.
	reFormalClause = regexp.MustCompile(`^(?:Dieser Beschluss untersteht|Veröffentlichung|Mitteilung)`)
	// reGrant is the one sentence a credit's clause I is: it names an amount
	// and grants it. A clause that refuses one — a minority's — does not
	// qualify, nor does one that goes on into a table after a colon.
	reGrant      = regexp.MustCompile(`^([^:]*?\b(?:bewilligt|zugesichert|genehmigt|gewährt)\.)`)
	reRefusal    = regexp.MustCompile(`\bnicht\s+(?:bewilligt|zugesichert|genehmigt|gewährt)\.$`)
	reMoneyGrant = regexp.MustCompile(`Fr\.`)
	reMoneyKind  = regexp.MustCompile(`(?i)kredit|beitrag|darlehen`)
	reDateSpace  = regexp.MustCompile(`[\s\x{a0}\x{2006}\x{2009}\x{202f}]+`)
)

// creditSummary is the card for a Vorlage that grants money, or nil. Only
// motions dated on or before asOf count; a zero asOf counts all.
func creditSummary(docs []docDTO, number string, asOf time.Time) *votes.Summary {
	until := asOf.Format(time.DateOnly)
	nr := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(number) + `[ \t\x{2009}\x{202f}]*[a-z]?[ \t]*$`)
	type motion struct {
		doc  docDTO
		head []string
	}
	var motions []motion
	for _, d := range docs {
		h := reMotionHead.FindStringSubmatch(d.Text)
		if h == nil || !nr.MatchString(runePrefix(d.Text, 700)) {
			continue
		}
		if !asOf.IsZero() && runePrefix(d.Date, len(time.DateOnly)) > until {
			continue
		}
		motions = append(motions, motion{d, h})
	}
	if len(motions) == 0 {
		return nil
	}
	sort.SliceStable(motions, func(i, j int) bool {
		if motions[i].doc.Date != motions[j].doc.Date {
			return motions[i].doc.Date < motions[j].doc.Date
		}
		return motions[i].doc.URL < motions[j].doc.URL
	})
	latest := motions[len(motions)-1]
	quote := grantOf(latest.doc.Text)
	if quote == "" {
		return nil
	}
	source := tidy(latest.head[1]) + " vom " + reDateSpace.ReplaceAllString(latest.head[2], " ")
	return &votes.Summary{Kind: votes.SummaryBill, Change: quote, Source: source, Site: kantonsratSite}
}

// grantOf quotes the first sentence of a motion's clause I when it grants
// money, or returns "". The quote ends in votes.Omission when the decision
// goes on beyond the clauses every decision has.
func grantOf(text string) string {
	r := reResolves.FindStringIndex(text)
	if r == nil {
		return ""
	}
	decision := text[r[1]:]
	one := reClauseOne.FindStringSubmatchIndex(decision)
	if one == nil {
		return ""
	}
	clause := decision[one[1]:]
	next, later := reClauseTwo, reLaterClause
	if decision[one[2]:one[3]] == "1" {
		next, later = reClauseTwoArabic, reLaterClauseArabic
	}
	end := len(clause)
	for _, re := range []*regexp.Regexp{next, reDecisionEnd} {
		if loc := re.FindStringIndex(clause); loc != nil && loc[0] < end {
			end = loc[0]
		}
	}
	rest := clause[end:]
	clause = tidy(clause[:end])

	g := reGrant.FindStringSubmatch(clause)
	if g == nil {
		return ""
	}
	sentence := g[1]
	if reRefusal.MatchString(sentence) || !reMoneyGrant.MatchString(sentence) ||
		!reMoneyKind.MatchString(sentence) || len(sentence) > maxCreditQuote {
		return ""
	}
	more := strings.TrimSpace(clause[len(sentence):]) != ""
	if loc := reReportStart.FindStringIndex(rest); loc != nil {
		rest = rest[:loc[0]]
	}
	for _, m := range later.FindAllStringSubmatch(rest, -1) {
		if !reFormalClause.MatchString(m[1]) {
			more = true
		}
	}
	if more {
		return sentence + " " + votes.Omission
	}
	return sentence
}
