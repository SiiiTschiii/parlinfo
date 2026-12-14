package zurichapi

import (
	"bytes"
	"fmt"
	"math"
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

// isMark reports whether s is nothing but combining marks.
func isMark(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.Is(unicode.Mn, r) {
			return false
		}
	}
	return true
}

// protocolLine is one line of a session protocol, as the page sets it.
type protocolLine struct {
	text string
	// size is the font size the line starts in: the protocol's own text is
	// set in 11 pt, the texts it reprints in 9.1 pt.
	size float64
	// unsure marks a line whose text cannot be trusted: a letter or digit the
	// reader found no width for, which it places by guesswork, so that a word
	// comes out scrambled ("nAn ,gnunhecbeA,nr gnluglieiwBB"),
	// or a private-use code point other than symbolDash, which stands for a
	// symbol-font glyph the card cannot know. Dashes the reader finds no width
	// for are placed right, and do not count.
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

// pageLines gathers one page's glyphs into lines, top to bottom, leaving out
// the running head and the page number.
//
// Glyphs whose baselines lie within a point of each other share a line. The
// generator draws some word gaps as a jump rather than a space, so a gap wider
// than a fifth of the font size is one.
func pageLines(glyphs []pdf.Text) []protocolLine {
	var ts []pdf.Text
	for _, g := range glyphs {
		g.S = strings.NewReplacer("\n", "", "\r", "").Replace(g.S)
		// The reader decodes a second, empty glyph after many a dash, umlaut
		// and closing quote: U+FFFD drawn with no width, standing for nothing
		// the page shows. One with a width stands for a character it could
		// not decode, and stays, for the line to be marked unsure.
		if g.W == 0 {
			g.S = strings.ReplaceAll(g.S, "\ufffd", "")
		}
		if g.S == "" || g.Y > pageBodyTop || g.Y < pageBodyBottom {
			continue
		}
		ts = append(ts, g)
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].Y > ts[j].Y })

	var lines []protocolLine
	for start := 0; start < len(ts); {
		end := start + 1
		for end < len(ts) && ts[start].Y-ts[end].Y < 1 {
			end++
		}
		row := append([]pdf.Text(nil), ts[start:end]...)
		sort.SliceStable(row, func(i, j int) bool { return row[i].X < row[j].X })
		var b strings.Builder
		right := math.Inf(-1)
		unsure := false
		// glued is set after a letter whose width the reader did not know
		// because a combining mark follows it: the next glyph's distance from
		// it says nothing, and only a space glyph separates the two.
		glued := false
		for k, g := range row {
			if g.S == symbolDash {
				g.S = "–"
			} else if isMark(g.S) {
				// An umlaut the generator draws as a letter and a combining
				// diaeresis: the mark belongs to the letter before it.
				b.WriteString(g.S)
				continue
			}
			marked := g.W == 0 && k+1 < len(row) && isMark(row[k+1].S)
			for _, r := range g.S {
				if unicode.Is(unicode.Co, r) || r == utf8.RuneError || (g.W == 0 && !marked && (unicode.IsLetter(r) || unicode.IsDigit(r))) {
					unsure = true
				}
			}
			if !glued && g.X-right > 0.2*g.FontSize && b.Len() > 0 && !strings.HasSuffix(b.String(), " ") && g.S != " " {
				b.WriteByte(' ')
			}
			b.WriteString(g.S)
			right = math.Max(right, g.X+g.W)
			glued = marked
		}
		if t := norm.NFC.String(strings.Join(strings.Fields(b.String()), " ")); t != "" {
			size := row[0].FontSize
			for _, g := range row {
				if strings.TrimSpace(g.S) != "" {
					size = g.FontSize
					break
				}
			}
			lines = append(lines, protocolLine{text: t, size: size, unsure: unsure})
		}
		start = end
	}
	return lines
}
