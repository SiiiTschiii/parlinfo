package zurichapi

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	"golang.org/x/text/unicode/norm"
)

// symbolDash is the dash some reprinted lists are set with: the minus of a
// symbol font, which the PDF maps to a private-use code point. It prints as a
// dash, and the card prints it as one.
const symbolDash = "\uf02d"

// protocolLine is one line of a session protocol, as the page sets it.
type protocolLine struct {
	text string
	// size is the font size the line starts in: the protocol's own text is
	// set in 11 pt, the texts it reprints in 9.1 pt.
	size float64
	// unsure marks a line whose text cannot be trusted: one with a character
	// the reader could not decode, or a private-use code point other than
	// symbolDash, which stands for a symbol-font glyph the card cannot know.
	unsure bool
}

// The protocol's page is A4, 842 pt high. Its running head — the page's
// Beschluss numbers and "20. Sitzung vom 4. November 2026" — sits above
// pageBodyTop, its page number below pageBodyBottom; neither is part of a
// text that runs on over a page break.
const (
	pageBodyTop    = 780.0
	pageBodyBottom = 60.0
)

// protocolLines reads a session protocol's text, line by line, page by page.
//
// The PDF is read by glyph position rather than as a text stream: the stream
// breaks the generator's runs into fragments ("(weiter", "-", ")entwickelt"),
// while the glyphs sit on the line they are printed on.
func protocolLines(data []byte) (lines []protocolLine, err error) {
	// The reader panics on some malformed input rather than returning an
	// error; a protocol it cannot read is a business without its card, not a
	// crashed run.
	defer func() {
		if r := recover(); r != nil {
			lines, err = nil, fmt.Errorf("zurichapi: protocol: unreadable PDF: %v", r)
		}
	}()
	data = headerFirst(data)
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("zurichapi: protocol: %w", err)
	}
	for i := 1; i <= r.NumPage(); i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		lines = append(lines, pageLines(page.Content().Text)...)
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("zurichapi: protocol: no text")
	}
	return lines, nil
}

// headerFirst moves the "%PDF-" line to the start of the file.
//
// gemeinderat-zuerich.ch serves its PDFs with a newline before the header,
// which the reader refuses. Dropping it would shift every offset the file's
// cross-reference table points at; swapping it behind the header line keeps
// the length, and so every offset, as it was.
func headerFirst(data []byte) []byte {
	i := bytes.Index(data, []byte("%PDF-"))
	if i <= 0 || i > 64 || len(bytes.TrimSpace(data[:i])) != 0 {
		return data
	}
	end := bytes.IndexAny(data[i:], "\r\n")
	if end < 0 {
		return data
	}
	out := make([]byte, 0, len(data))
	out = append(out, data[i:i+end]...)
	out = append(out, data[:i]...)
	return append(out, data[i+end:]...)
}

// pdfRun is what one show operator draws: glyphs in reading order, starting
// where the page puts them.
type pdfRun struct {
	glyphs []pdf.Text
	x, y   float64
	// right is where the run ends. It is unknown, and endless false, for a run
	// the reader cannot measure: see pageRuns.
	right   float64
	endless bool
}

// pageRuns splits a page's glyphs into the runs they were drawn in: the reader
// closes each with a newline glyph.
//
// A run's start is the page's own, and its glyphs come in reading order, but
// the reader's positions within it drift: it leaves out the word spacing a
// justified line is set with, at every space, and the advance of a glyph whose
// width it does not know. So the glyphs are kept in the order they come, not
// sorted by position, and a run holding either has no known end.
func pageRuns(glyphs []pdf.Text) []pdfRun {
	var runs []pdfRun
	var cur pdfRun
	flush := func() {
		if len(cur.glyphs) > 0 {
			runs = append(runs, cur)
		}
		cur = pdfRun{}
	}
	for _, g := range glyphs {
		if strings.ContainsAny(g.S, "\r\n") {
			flush()
			continue
		}
		// The reader decodes a second, empty glyph after many a dash, umlaut
		// and closing quote: U+FFFD drawn with no width, standing for nothing
		// the page shows. One with a width stands for a character it could
		// not decode, and stays, for the line to be marked unsure.
		if g.W == 0 {
			g.S = strings.ReplaceAll(g.S, "\ufffd", "")
		}
		if g.S == "" {
			continue
		}
		if len(cur.glyphs) > 0 && math.Abs(g.Y-cur.y) >= 1 {
			flush()
		}
		if len(cur.glyphs) == 0 {
			cur.x, cur.y = g.X, g.Y
		}
		// A jump inside a run is a word gap too: the distance between two
		// neighbours is right wherever the first one's width is known.
		if n := len(cur.glyphs); n > 0 {
			if prev := cur.glyphs[n-1]; prev.W > 0 && prev.S != " " && wordGap(prev.X+prev.W, g) {
				cur.glyphs = append(cur.glyphs, pdf.Text{S: " ", FontSize: g.FontSize})
			}
		}
		cur.glyphs = append(cur.glyphs, g)
		cur.right = math.Max(cur.right, g.X+g.W)
		if g.S == " " || g.W == 0 {
			cur.endless = true
		}
	}
	flush()
	return runs
}

// wordGap reports whether g starts far enough right of x for a word gap: more
// than a fifth of the font size.
func wordGap(x float64, g pdf.Text) bool {
	return g.S != " " && g.X-x > 0.2*g.FontSize
}

var (
	// openings closes the gap a jump after an opening quote or bracket
	// leaves: neither is ever set off by a space.
	openings = strings.NewReplacer("« ", "«", "( ", "(")
	// reRangeGap is the gap a jump leaves inside a range of years, "2027– 2030".
	reRangeGap = regexp.MustCompile(`(\d{4})– (\d{4})`)
	// reTightNumber is a list's number run into its first word, "1.Die".
	reTightNumber = regexp.MustCompile(`^(\d{1,2}\.)(\p{L})`)
)

// tidyLine sets a line's word gaps right: runs of spaces are one, and the few
// gaps the reader is known to place wrong are closed or opened. An umlaut
// drawn as a letter and a combining diaeresis is made one letter.
func tidyLine(s string) string {
	s = openings.Replace(strings.Join(strings.Fields(s), " "))
	s = reRangeGap.ReplaceAllString(s, "$1–$2")
	s = reTightNumber.ReplaceAllString(s, "$1 $2")
	return norm.NFC.String(s)
}

// pageLines gathers one page's runs into lines, top to bottom, leaving out
// the running head and the page number.
//
// Runs whose baselines lie within a point of each other share a line. The
// generator draws some word gaps as a jump rather than a space, so a jump is
// read as one, where the run before it has a known end.
func pageLines(glyphs []pdf.Text) []protocolLine {
	var rs []pdfRun
	for _, r := range pageRuns(glyphs) {
		if r.y <= pageBodyTop && r.y >= pageBodyBottom {
			rs = append(rs, r)
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].y > rs[j].y })

	var lines []protocolLine
	for start := 0; start < len(rs); {
		end := start + 1
		for end < len(rs) && rs[start].y-rs[end].y < 1 {
			end++
		}
		row := append([]pdfRun(nil), rs[start:end]...)
		sort.SliceStable(row, func(i, j int) bool { return row[i].x < row[j].x })
		var b strings.Builder
		size := 0.0
		unsure := false
		for k, run := range row {
			if k > 0 && !row[k-1].endless && wordGap(row[k-1].right, run.glyphs[0]) {
				b.WriteByte(' ')
			}
			for _, g := range run.glyphs {
				if g.S == symbolDash {
					g.S = "–"
				}
				for _, r := range g.S {
					if unicode.Is(unicode.Co, r) || r == utf8.RuneError {
						unsure = true
					}
				}
				if size == 0 && strings.TrimSpace(g.S) != "" {
					size = g.FontSize
				}
				b.WriteString(g.S)
			}
		}
		// A list's dash is set off by a jump from a glyph of unknown width.
		if rest, ok := strings.CutPrefix(b.String(), "–"); ok {
			if r, _ := utf8.DecodeRuneInString(rest); unicode.IsLetter(r) {
				b.Reset()
				b.WriteString("– " + rest)
			}
		}
		if t := tidyLine(b.String()); t != "" {
			lines = append(lines, protocolLine{text: t, size: size, unsure: unsure})
		}
		start = end
	}
	return lines
}
