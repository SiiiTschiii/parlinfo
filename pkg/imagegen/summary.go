package imagegen

import (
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
// Each quoted text names its own source on the line under it. A drafted
// initiative quotes two — the text it was filed with and the committee's press
// release — and one source line at the bottom read as though both came from
// the press release.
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
	// summaryBarWidth and summaryIndent set the quote bar beside each text.
	summaryBarWidth = 8
	summaryIndent   = 34
	// summaryAskedShare is the most of the room a drafted initiative's demand
	// may take when the two texts do not both fit: the draft is what was
	// voted on, so it is what keeps the space.
	summaryAskedShare = 0.35
	// summaryCut marks a quote cut short, as parlament.ch's own excerpts do.
	summaryCut = " […]"
)

// HasSummaryCard reports whether GenerateCards draws a summary card for the
// group: whenever its business has a summary (votes.GroupSummary).
func HasSummaryCard(group []votes.Vote) bool {
	return votes.GroupSummary(group) != nil
}

// summarySection is one quoted text: its label, where a card has two, the text,
// and its source.
type summarySection struct {
	label, text, source string
}

// summaryContent is what the card for s says, in l.
func summaryContent(s *votes.Summary, l votes.Language) (heading string, sections []summarySection) {
	w := voteformat.W(l)
	asked := summarySection{text: s.Asked, source: w.SubmittedText}
	change := summarySection{text: s.Change, source: s.Source}
	switch s.Kind {
	case votes.SummaryMotion:
		return w.AsksMotion, []summarySection{asked}
	case votes.SummaryPostulate:
		return w.AsksPostulate, []summarySection{asked}
	case votes.SummaryInitiative:
		return w.AsksInitiative, []summarySection{asked}
	case votes.SummaryCantonal:
		return w.AsksCanton, []summarySection{asked}
	case votes.SummaryBill:
		return w.Changes, []summarySection{change}
	case votes.SummaryImplemented:
		asked.label, change.label = w.AskedLabel, w.DraftLabel
		return w.Changes, []summarySection{asked, change}
	}
	return "", nil
}

// summaryLayout is the card set at one body size.
type summaryLayout struct {
	heading []string
	body    font.Face
	labels  [][]string // per section; nil where there is none
	texts   [][]string // per section, wrapped
	sources [][]string // per section, wrapped
	footer  []string
}

func (sl summaryLayout) sectionHeight(i int, fonts *fontSet) int {
	h := frac(fonts.statLabel, 1.0)
	if len(sl.labels[i]) > 0 {
		h += len(sl.labels[i])*lineHeight(fonts.statLabel) + frac(fonts.statLabel, 0.6)
	}
	h += sl.textHeight(len(sl.texts[i]))
	h += frac(fonts.statLabel, 0.4) + len(sl.sources[i])*lineHeight(fonts.statLabel)
	return h
}

func (sl summaryLayout) textHeight(lines int) int {
	return lines * (lineHeight(sl.body) + frac(sl.body, summaryLineGap))
}

func (sl summaryLayout) height(fonts *fontSet) int {
	h := len(sl.heading)*lineHeight(fonts.boldHeading) + frac(fonts.boldHeading, 0.6)
	for i := range sl.texts {
		h += sl.sectionHeight(i, fonts)
	}
	h += frac(fonts.statLabel, 1.0) + frac(fonts.small, 0.8) + len(sl.footer)*lineHeight(fonts.small)
	return h
}

// fitSummary sets the card in the room it has: every text whole at the largest
// size that allows it, or, at summaryBodyMin, cut to what fills the room.
func fitSummary(heading string, sections []summarySection, footer string, room int, fonts *fontSet) (summaryLayout, error) {
	maxW := imgWidth - 2*padding
	textW := maxW - summaryIndent
	sl := summaryLayout{
		heading: wrapText(fonts.boldHeading, heading, maxW),
		labels:  make([][]string, len(sections)),
		texts:   make([][]string, len(sections)),
		sources: make([][]string, len(sections)),
		footer:  wrapText(fonts.small, footer, maxW),
	}
	for i, s := range sections {
		if s.label != "" {
			sl.labels[i] = wrapText(fonts.statLabel, strings.ToUpper(s.label), textW)
		}
		sl.sources[i] = wrapText(fonts.statLabel, "— "+s.source, textW)
	}
	for size := summaryBodyMax; size >= summaryBodyMin; size -= summaryBodyStep {
		f, err := loadFace(goregular.TTF, size)
		if err != nil {
			return summaryLayout{}, err
		}
		sl.body = f
		for i, s := range sections {
			sl.texts[i] = wrapText(f, s.text, textW)
		}
		if sl.height(fonts) <= room {
			return sl, nil
		}
	}

	// Too long even at the smallest size: give each text the lines it can
	// have and cut it there.
	for i := range sl.texts {
		sl.texts[i] = nil
	}
	left := room - sl.height(fonts)
	stride := lineHeight(sl.body) + frac(sl.body, summaryLineGap)
	lines := left / stride
	if len(sections) == 2 {
		askedLines := len(wrapText(sl.body, sections[0].text, textW))
		if most := int(float64(lines) * summaryAskedShare); askedLines > most {
			askedLines = most
		}
		if askedLines < 1 {
			askedLines = 1
		}
		sl.texts[0] = cutToLines(sl.body, sections[0].text, textW, askedLines)
		sl.texts[1] = cutToLines(sl.body, sections[1].text, textW, lines-len(sl.texts[0]))
	} else if len(sections) == 1 {
		sl.texts[0] = cutToLines(sl.body, sections[0].text, textW, lines)
	}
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
	words := strings.Fields(text)
	// Start from the words of the first n lines: the cut is at or just
	// before them, and counting down from the whole text would rewrap a
	// long press release once per word.
	// A word too wide for the column is split into several lines, so the
	// count can exceed the text's own words.
	keep := min(len(strings.Fields(strings.Join(all[:n], " "))), len(words))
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
	tail := len(strings.Fields(lastLine[len(lastLine)-1]))
	for j := len(kept) - 1; j >= len(kept)-tail && j > 0; j-- {
		if endsSentence(kept[j]) {
			kept = kept[:j+1]
			break
		}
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
	heading, sections := summaryContent(s, l)
	sl, err := fitSummary(heading, sections, voteformat.W(l).FullText, imgHeight-inset-2*padding, fonts)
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

	for i := range sections {
		cur.gap(fonts.statLabel, 1.0)
		for _, line := range sl.labels[i] {
			if img != nil {
				drawTrackedText(img, fonts.statLabel, padding+summaryIndent, cur.baseline(fonts.statLabel), line, 2, quiet)
			}
			cur.advance(fonts.statLabel)
		}
		if len(sl.labels[i]) > 0 {
			cur.gap(fonts.statLabel, 0.6)
		}
		top := cur.y
		for _, line := range sl.texts[i] {
			if img != nil {
				drawShadowedText(img, sl.body, nil, padding+summaryIndent, cur.baseline(sl.body), line, bg)
			}
			cur.advance(sl.body)
			cur.gap(sl.body, summaryLineGap)
		}
		if img != nil && len(sl.texts[i]) > 0 {
			bar := color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
			if len(sections) > 1 && i == 0 {
				bar = blend(bg, 0x90) // the demand is context; the draft is the news
			}
			draw.Draw(img, image.Rect(padding, top, padding+summaryBarWidth, cur.y-frac(sl.body, summaryLineGap)), image.NewUniform(bar), image.Point{}, draw.Src)
		}
		cur.gap(fonts.statLabel, 0.4)
		for _, line := range sl.sources[i] {
			drawPlainLine(img, fonts.statLabel, padding+summaryIndent, cur.baseline(fonts.statLabel), line, quiet)
			cur.advance(fonts.statLabel)
		}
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

// summaryAlt describes the summary card: the heading, then each text with its
// source.
func summaryAlt(group []votes.Vote) string {
	s := votes.GroupSummary(group)
	if s == nil {
		return ""
	}
	heading, sections := summaryContent(s, group[0].Language)
	// Each text gets an equal share of the cap, so a long first text cannot
	// crowd the second, or its source, out of the description.
	share := (maxAltRunes - len([]rune(heading))) / len(sections)
	var b strings.Builder
	b.WriteString(heading)
	for _, sec := range sections {
		b.WriteString("\n\n")
		frame := " (" + sec.source + ")"
		if sec.label != "" {
			frame += sec.label + ": "
		}
		text := capRunes(sec.text, share-len([]rune(frame))-2)
		if sec.label != "" {
			b.WriteString(sec.label + ": ")
		}
		b.WriteString(text + " (" + sec.source + ")")
	}
	return capRunes(b.String(), maxAltRunes)
}
