package imagegen

import (
	"image"
	"image/color"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

// A vote card's title comes in two parts: who brought the business, small, and
// what it is about, large and bold.
//
// The two used to run together in one regular face — "Motion von Philipp
// Bregy (Mitte): Ausweitung der Zuständigkeiten …" — and a member of the
// Nationalrat wrote that a reader had to search the card for what the vote was
// about. The subject is what a reader looks for first, so it is set apart in
// the largest type on the card; the type and the names above it say who is
// behind it, which matters but is read second.

const (
	// kickerSize is the face of the line above the subject, and of the
	// question line below it: the size the Fraktion table uses, so neither
	// competes with the subject.
	kickerSize = 30.0
	// kickerAlpha is how far that line is mixed towards white: readable on
	// every palette colour, a step quieter than the subject.
	kickerAlpha = 0xD0
	// subjectBoost is how much larger than the old regular title the bold
	// subject may start. The subject no longer carries the names, so it is
	// usually short, and the room the names took is its to use.
	subjectBoost = 8.0
)

// titleBlock is a card title, fitted: the kicker lines, the subject lines and
// their face, and the question lines.
type titleBlock struct {
	kicker   []string
	face     font.Face // the subject's
	lines    []string  // the subject's
	question []string
	small    font.Face // the kicker's and the question's
}

// kickerHeight is the space the kicker takes, gap included.
func (t titleBlock) kickerHeight() int {
	if len(t.kicker) == 0 {
		return 0
	}
	return len(t.kicker)*(lineHeight(t.small)+frac(t.small, 0.1)) + frac(t.small, 0.4)
}

// questionHeight is the space the question takes, gap included.
func (t titleBlock) questionHeight() int {
	if len(t.question) == 0 {
		return 0
	}
	return frac(t.small, 0.2) + len(t.question)*lineHeight(t.small)
}

// height is the space draw takes.
func (t titleBlock) height() int {
	return t.kickerHeight() + titleBlockHeight(t.face, len(t.lines)) + t.questionHeight()
}

// text is every line of the block, in order: what a reader sees on the card.
func (t titleBlock) text() []string {
	out := append([]string(nil), t.kicker...)
	out = append(out, t.lines...)
	return append(out, t.question...)
}

// draw sets the block centred, from the cursor down. With img nil it only
// advances the cursor, exactly as far as height says.
func (t titleBlock) draw(img *image.RGBA, cur *layoutCursor, bg color.RGBA) {
	quiet := blend(bg, kickerAlpha)
	for _, l := range t.kicker {
		drawCenteredPlain(img, t.small, cur.baseline(t.small), l, quiet)
		cur.advance(t.small)
		cur.gap(t.small, 0.1)
	}
	if len(t.kicker) > 0 {
		cur.gap(t.small, 0.4)
	}
	for _, l := range t.lines {
		if img != nil {
			drawCenteredText(img, t.face, nil, cur.baseline(t.face), l, bg)
		}
		cur.advance(t.face)
		cur.gap(t.face, titleLineGapFactor)
	}
	if len(t.question) > 0 {
		cur.gap(t.small, 0.2)
		for _, l := range t.question {
			drawCenteredPlain(img, t.small, cur.baseline(t.small), l, quiet)
			cur.advance(t.small)
		}
	}
}

// drawCenteredPlain draws a line centred in c, with no shadow: the quiet lines
// sit back from the white ones, and a shadow would lift them forward again.
func drawCenteredPlain(img *image.RGBA, face font.Face, y int, text string, c color.Color) {
	if img == nil {
		return
	}
	w := font.MeasureString(face, text).Ceil()
	(&font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P((imgWidth-w)/2, y)}).DrawString(text)
}

// fitSplitTitle fits a title of kicker, subject and question into available.
//
// Only the subject shrinks: from maxSize+subjectBoost down to titleFontMin in
// bold, the kicker and the question staying at kickerSize. It reports whether
// the subject got in whole; when it did not, its last lines are cut at the
// smallest size with an ellipsis, like any title.
func fitSplitTitle(kicker, subject, question string, maxWidth, available int, maxSize float64) (titleBlock, bool, error) {
	small, err := loadFace(goregular.TTF, kickerSize)
	if err != nil {
		return titleBlock{}, false, err
	}
	t := titleBlock{small: small}
	if k := strings.TrimSpace(kicker); k != "" {
		t.kicker = wrapText(small, k, maxWidth)
	}
	if q := strings.TrimSpace(question); q != "" {
		t.question = wrapText(small, q, maxWidth)
	}
	room := available - t.kickerHeight() - t.questionHeight()
	for size := maxSize + subjectBoost; size >= titleFontMin; size -= titleFontStep {
		f, err := loadFace(gobold.TTF, size)
		if err != nil {
			return titleBlock{}, false, err
		}
		t.face, t.lines = f, wrapText(f, subject, maxWidth)
		if titleBlockHeight(f, len(t.lines)) <= room && widestWord(f, subject) <= maxWidth {
			return t, true, nil
		}
	}
	t.lines = ellipsizeLines(t.face, t.lines, maxWidth, room)
	return t, false, nil
}

// splitOwnTitle splits a title that names its filers itself into those and the
// subject: "Postulat von Ivo Bieri (SP) vom 12.03.2025 betreffend Velowege"
// becomes "Postulat von Ivo Bieri (SP) vom 12.03.2025" and "Velowege".
//
// Only the Gemeinderat titles its business that way; every other source
// serves the filers apart (votes.Affair.Authors), and the kicker is composed
// from them. A title without the word is all subject.
func splitOwnTitle(title string) (string, string) {
	const sep = " betreffend "
	i := strings.Index(title, sep)
	if i <= 0 || !strings.Contains(title[:i], " von ") && !strings.Contains(title[:i], " der ") {
		return "", title
	}
	subject := strings.TrimSpace(title[i+len(sep):])
	if subject == "" {
		return "", title
	}
	return strings.TrimSpace(title[:i]), upperFirst(subject)
}

// upperFirst capitalises a subject that began mid-sentence.
func upperFirst(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}
