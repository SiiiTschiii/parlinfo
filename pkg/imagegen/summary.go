package imagegen

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"unicode"

	"github.com/siiitschiii/parlinfo/pkg/voteposting/voteformat"
	"github.com/siiitschiii/parlinfo/pkg/votes"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

// The summary card says what the business asks for or changes, quoted from
// the parliament (votes.Summary). It comes second, straight after the card
// with the result: what happened, then what it was about, then where the
// business goes next.
//
// The quoted text names its source on the line under it: the text the
// business was filed with, the Federal Council's press release on a bill, the
// motion a Kantonsrat credit is decided on, or the Stadtrat's Weisung.
//
// The text fills the card. It is set as large as it fits whole, down to
// summaryBodyMin; only a text too long for the card even then is cut, at the
// last word that fits, or at a sentence end when one is close.

const (
	summaryBodyMax  = 40.0
	summaryBodyMin  = 28.0
	summaryBodyStep = 2.0
	// summaryLineGap is the whitespace between two body lines, as a fraction
	// of the line height: looser than a title's, for reading a paragraph.
	summaryLineGap = 0.3
	// summaryBarWidth and summaryIndent set the quote bar beside the text.
	summaryBarWidth = 8
	summaryIndent   = 34
	// summaryCut marks a quote cut short, as parlament.ch's own excerpts do.
	summaryCut = " " + votes.Omission
)

// HasSummaryCard reports whether GenerateCards draws a summary card for the
// group: whenever its business has a summary (votes.GroupSummary).
func HasSummaryCard(group []votes.Vote) bool {
	return votes.GroupSummary(group) != nil
}

// summaryContent is what the card for s says, in l: its heading, the quoted
// text and where that text comes from.
func summaryContent(s *votes.Summary, l votes.Language) (heading, text, source string) {
	w := voteformat.W(l)
	submitted := w.SubmittedText
	if s.ChangeRequested {
		submitted += "; " + w.ChangeAsked
	}
	switch s.Kind {
	case votes.SummaryMotion:
		return w.AsksMotion, s.Asked, submitted
	case votes.SummaryPostulate:
		return w.AsksPostulate, s.Asked, submitted
	case votes.SummaryInitiative:
		return w.AsksInitiative, s.Asked, submitted
	case votes.SummaryCantonal:
		return w.AsksCanton, s.Asked, submitted
	case votes.SummaryBill:
		return w.About, s.Change, s.Source
	}
	return "", "", ""
}

// summaryLayout is the card set at one body size.
type summaryLayout struct {
	heading []string
	body    font.Face
	text    []string // wrapped
	source  []string // wrapped
	footer  []string
}

func (sl summaryLayout) textHeight(lines int) int {
	return lines * (lineHeight(sl.body) + frac(sl.body, summaryLineGap))
}

func (sl summaryLayout) height(fonts *fontSet) int {
	h := len(sl.heading)*lineHeight(fonts.boldHeading) + frac(fonts.boldHeading, 0.6)
	h += frac(fonts.statLabel, 1.0) + sl.textHeight(len(sl.text))
	h += frac(fonts.statLabel, 0.4) + len(sl.source)*lineHeight(fonts.statLabel)
	h += frac(fonts.statLabel, 1.0) + frac(fonts.small, 0.8) + len(sl.footer)*lineHeight(fonts.small)
	return h
}

// fitSummary sets the card in the room it has: the text whole at the largest
// size that allows it, or, at summaryBodyMin, cut to what fills the room.
func fitSummary(heading, text, source, footer string, room int, fonts *fontSet) (summaryLayout, error) {
	maxW := imgWidth - 2*padding
	textW := maxW - summaryIndent
	sl := summaryLayout{
		heading: wrapText(fonts.boldHeading, heading, maxW),
		source:  wrapText(fonts.statLabel, "— "+source, textW),
		footer:  wrapText(fonts.small, footer, maxW),
	}
	for size := summaryBodyMax; size >= summaryBodyMin; size -= summaryBodyStep {
		f, err := loadFace(goregular.TTF, size)
		if err != nil {
			return summaryLayout{}, err
		}
		sl.body = f
		sl.text = wrapText(f, text, textW)
		if sl.height(fonts) <= room {
			return sl, nil
		}
	}

	// Too long even at the smallest size: cut it to the lines there is room
	// for.
	sl.text = nil
	stride := lineHeight(sl.body) + frac(sl.body, summaryLineGap)
	sl.text = cutToLines(sl.body, text, textW, (room-sl.height(fonts))/stride)
	return sl, nil
}

// cutToLines wraps text into at most n lines, ending a cut text with
// summaryCut. It keeps every word that fits, unless a sentence ends within the
// last line kept: then it ends there, so the quote stops on a full stop
// rather than mid-sentence, at the cost of less than a line.
func cutToLines(face font.Face, text string, width, n int) []string {
	if n < 1 {
		n = 1
	}
	all := wrapText(face, text, width)
	if len(all) <= n {
		return all
	}
	words := wordsOf(text)
	// Start from the words of the first n lines: the cut is at or just
	// before them, and counting down from the whole text would rewrap a
	// long press release once per word.
	// A word too wide for the column is split into several lines, so the
	// count can exceed the text's own words.
	keep := min(len(wordsOf(strings.Join(all[:n], " "))), len(words))
	for keep > 0 && len(wrapText(face, strings.Join(words[:keep], " ")+summaryCut, width)) > n {
		keep--
	}
	if keep == 0 {
		// Not even the first word fits in n lines with the cut mark: it is
		// one over-long word, so show what of it fits.
		return all[:n]
	}
	kept := words[:keep]
	lastLine := wrapText(face, strings.Join(kept, " "), width)
	tail := len(wordsOf(lastLine[len(lastLine)-1]))
	for j := len(kept) - 1; j >= len(kept)-tail && j > 0; j-- {
		if endsSentence(kept[j]) {
			kept = kept[:j+1]
			break
		}
	}
	// A cut just after an omission the quote marks itself needs no second
	// mark.
	for len(kept) > 1 && kept[len(kept)-1] == votes.Omission {
		kept = kept[:len(kept)-1]
	}
	return wrapText(face, strings.Join(kept, " ")+summaryCut, width)
}

// endsSentence reports whether a word closes a sentence: it ends in a full
// stop, a question or an exclamation mark, and is no abbreviation — "Abs.",
// "Art." and "z.B." are short, and "2026." is a date or a number.
func endsSentence(word string) bool {
	w := strings.TrimRight(word, "»\"’)")
	if !strings.HasSuffix(w, ".") && !strings.HasSuffix(w, "!") && !strings.HasSuffix(w, "?") {
		return false
	}
	letters := 0
	for _, r := range w {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters > 4
}

// layoutSummaryCard draws the card for the group's summary.
func layoutSummaryCard(img *image.RGBA, cur *layoutCursor, inset int, group []votes.Vote, bg color.RGBA, fonts *fontSet) error {
	s := votes.GroupSummary(group)
	if s == nil {
		return nil
	}
	l := group[0].Language
	heading, text, source := summaryContent(s, l)
	sl, err := fitSummary(heading, text, source, fmt.Sprintf(voteformat.W(l).FullText, s.Site), imgHeight-inset-2*padding, fonts)
	if err != nil {
		return err
	}
	maxW := imgWidth - 2*padding
	quiet := blend(bg, 0xC0)

	for _, line := range sl.heading {
		if img != nil {
			drawCenteredText(img, fonts.boldHeading, nil, cur.baseline(fonts.boldHeading), line, bg)
		}
		cur.advance(fonts.boldHeading)
	}
	cur.gap(fonts.boldHeading, 0.6)
	if img != nil {
		drawHLine(img, cur.y, padding, padding+maxW, semiWhite)
	}

	cur.gap(fonts.statLabel, 1.0)
	top := cur.y
	for _, line := range sl.text {
		if img != nil {
			drawShadowedText(img, sl.body, nil, padding+summaryIndent, cur.baseline(sl.body), line, bg)
		}
		cur.advance(sl.body)
		cur.gap(sl.body, summaryLineGap)
	}
	if img != nil && len(sl.text) > 0 {
		draw.Draw(img, image.Rect(padding, top, padding+summaryBarWidth, cur.y-frac(sl.body, summaryLineGap)), image.NewUniform(color.White), image.Point{}, draw.Src)
	}
	cur.gap(fonts.statLabel, 0.4)
	for _, line := range sl.source {
		drawPlainLine(img, fonts.statLabel, padding+summaryIndent, cur.baseline(fonts.statLabel), line, quiet)
		cur.advance(fonts.statLabel)
	}

	cur.gap(fonts.statLabel, 1.0)
	if img != nil {
		drawHLine(img, cur.y, padding, padding+maxW, semiWhite)
	}
	cur.gap(fonts.small, 0.8)
	for _, line := range sl.footer {
		drawCenteredPlain(img, fonts.small, cur.baseline(fonts.small), line, blend(bg, kickerAlpha))
		cur.advance(fonts.small)
	}
	return nil
}

// drawPlainLine draws a left-aligned line in c, with no shadow.
func drawPlainLine(img *image.RGBA, face font.Face, x, y int, text string, c color.Color) {
	if img == nil {
		return
	}
	(&font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}).DrawString(text)
}

// summaryAlt describes the summary card: the heading, then the text with its
// source.
func summaryAlt(group []votes.Vote) string {
	s := votes.GroupSummary(group)
	if s == nil {
		return ""
	}
	heading, text, source := summaryContent(s, group[0].Language)
	frame := heading + "\n\n" + " (" + source + ")"
	return capRunes(heading+"\n\n"+capRunes(text, maxAltRunes-len([]rune(frame)))+" ("+source+")", maxAltRunes)
}
