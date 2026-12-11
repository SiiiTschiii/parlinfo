package imagegen

import (
	"image"
	"image/color"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/voteposting/voteformat"
	"github.com/siiitschiii/parlinfo/pkg/votes"
	"golang.org/x/image/font"
)

// A vote card states its result last, under the numbers it follows from:
// the mark the overview rows use and the verdict in words, "☑ Angenommen".
//
// It used to open the card, as a large emoji above the title. That read the
// card backwards — a verdict on something not yet named — and once the title
// had grown a kicker the emoji sat far above everything it concerned. Placed
// after the counts it reads as the story does: what was voted on, how the
// chamber voted, so it was adopted. The mark is the overview rows' own, so a
// result looks the same on every card of every body.

// conclusion is what the line says: the mark and the words, or nothing for a
// vote whose source states no verdict.
type conclusion struct {
	mark markKind
	word string
}

// conclusionOf is the line for v. An Auswahl vote states the option chosen,
// as the source words it; a vote with a verdict gets its mark and the verdict
// in the post's language; any other vote — the Kantonsrat's, whose source
// does not say which proposal Ja stood for — gets no line at all.
func conclusionOf(v votes.Vote) conclusion {
	if voteformat.IsAuswahlVote(voteformat.CountsOf(v)) {
		return conclusion{word: strings.ToUpper(strings.TrimSpace(v.Decision))}
	}
	if !voteformat.HasVerdict(v) {
		return conclusion{}
	}
	k, _ := voteMark(v)
	return conclusion{mark: k, word: voteformat.GetVoteResultText(v.Language, voteformat.Verdict(v))}
}

func (c conclusion) empty() bool { return c.word == "" }

// conclusionGap is the space between the numbers and the line.
func conclusionGap(fonts *fontSet) int { return frac(fonts.boldHeading, 0.9) }

// height is the space the line takes under the numbers, gap included, or 0.
func (c conclusion) height(fonts *fontSet) int {
	if c.empty() {
		return 0
	}
	return conclusionGap(fonts) + lineHeight(fonts.boldHeading)
}

// draw sets the line centred under the cursor: the mark on the capitals of
// the words, as on an overview row.
func (c conclusion) draw(img *image.RGBA, cur *layoutCursor, bg color.RGBA, fonts *fontSet) {
	if c.empty() {
		return
	}
	cur.y += conclusionGap(fonts)
	face := fonts.boldHeading
	if img != nil {
		size, gap := 0, 0
		if c.mark == markAccepted || c.mark == markRejected {
			size, gap = markSize(face)+8, 18
		}
		w := font.MeasureString(face, c.word).Ceil()
		x := (imgWidth - size - gap - w) / 2
		base := cur.baseline(face)
		if size > 0 {
			capH := face.Metrics().Ascent.Ceil() * 72 / 100
			drawMark(img, x, base-capH/2-size/2, size, overviewRow{mark: c.mark}, face, bg)
		}
		drawShadowedText(img, face, nil, x+size+gap, base, c.word, bg)
	}
	cur.advance(face)
}
