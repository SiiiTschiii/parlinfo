package parlamentch

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// srProtocol is what a Ständerat Abstimmungsprotokoll says: the PDF the
// Parlamentsdienste generate for every vote of the chamber, with the tally and
// every member's vote. Unlike the Nationalrat's, these votes are in no
// structured feed: the protocol is the record.
type srProtocol struct {
	// Business is the business's short number ("25.058") and Bill the draft
	// of it voted on ("-1"), from the header's "25.058-1"; 0 when the header
	// has no suffix.
	Business string
	Bill     int64
	// Ref is the vote's registration number, which the Bulletin names VoteId.
	Ref int64
	// Subject is the "Gegenstand / Objet du vote", typed by hand:
	// "Gesamtabstimmung", "Schlussabstimmung", "Art. 2", "Gesamtabstimmung
	// Bundesbeschluss 2".
	Subject string
	// Time is when the vote was taken, in Zürich.
	Time time.Time
	// MeaningYes and MeaningNo say what Ja and Nein stood for, in German only.
	MeaningYes, MeaningNo string
	// Totals is the legend's count for each mark; see srMarks.
	Totals map[string]int
	// Rows is every member's line, in the order printed.
	Rows []srRow
}

// srRow is one member's line in the protocol.
type srRow struct {
	LastName, FirstName, Canton string
	// Mark is one of srMarks.
	Mark string
}

// srMarks are the protocol's vote marks: Ja, Nein, Enthaltung, entschuldigt,
// hat nicht teilgenommen, and the President, who votes only to break a tie
// and is marked P otherwise.
var srMarks = []string{"+", "-", "=", "E", "0", "P"}

func isSRMark(s string) bool {
	for _, m := range srMarks {
		if s == m {
			return true
		}
	}
	return false
}

var (
	reSRHeaderNumber = regexp.MustCompile(`^(\d{2}\.\d{3,4})(?:-(\d+))?$`)
	reSRRef          = regexp.MustCompile(`^Ref\.\s*(\d+)$`)
	reSRCanton       = regexp.MustCompile(`^[A-Z]{2}$`)
	reSRDateTime     = regexp.MustCompile(`\d{2}\.\d{2}\.\d{4} \d{2}:\d{2}:\d{2}`)
)

// parseSRProtocol reads an Abstimmungsprotokoll and checks it against itself:
// every member line must carry a known mark and canton, and the lines must add
// up to the legend, mark by mark. A protocol that does not is refused rather
// than half read, since a post built from it would state a wrong tally.
//
// The PDF is read by position, not as a text stream. Its member list is two
// tables side by side, each line of which the text order interleaves; and a
// surname too long for its column wraps onto a line of its own
// ("Gmür-" above "Schönenberger"). So the glyphs are gathered into lines by
// their height on the page, the lines into cells by the gaps between glyphs,
// and the cells into columns by where each half of the page starts.
func parseSRProtocol(data []byte) (*srProtocol, error) {
	lines, err := srLines(data)
	if err != nil {
		return nil, err
	}

	p := &srProtocol{Totals: map[string]int{}}
	var (
		mid = srMidline(lines)
		// The rows a wrapped surname would continue, by index into p.Rows;
		// -1 for none.
		lastLeft, lastRight = -1, -1
		lastY               = math.Inf(1)
	)
	for _, l := range lines {
		texts := l.texts()
		switch {
		case len(texts) == 0:
			continue
		case p.Business == "" && reSRHeaderNumber.MatchString(texts[0]):
			m := reSRHeaderNumber.FindStringSubmatch(texts[0])
			p.Business = m[1]
			if m[2] != "" {
				p.Bill, _ = strconv.ParseInt(m[2], 10, 64)
			}
			for _, t := range texts[1:] {
				if r := reSRRef.FindStringSubmatch(t); r != nil {
					p.Ref, _ = strconv.ParseInt(r[1], 10, 64)
				}
			}
			continue
		case strings.HasPrefix(texts[0], "Gegenstand / Objet du vote:"):
			p.Subject = srValue(texts, "Gegenstand / Objet du vote:")
			continue
		case strings.HasPrefix(texts[0], "Abstimmung vom / Vote du:"):
			s := reSRDateTime.FindString(strings.Join(texts, " "))
			t, err := time.ParseInLocation("02.01.2006 15:04:05", s, zurich)
			if err != nil {
				return nil, fmt.Errorf("parlamentch: protocol: vote time %q: %w", s, err)
			}
			p.Time = t
			continue
		case strings.HasPrefix(texts[0], "Bedeutung Ja / Signification du oui:"):
			p.MeaningYes = srValue(texts, "Bedeutung Ja / Signification du oui:")
			continue
		case strings.HasPrefix(texts[0], "Bedeutung Nein / Signification du non:"):
			p.MeaningNo = srValue(texts, "Bedeutung Nein / Signification du non:")
			continue
		}

		if mark, n, ok := srLegend(texts); ok {
			if _, dup := p.Totals[mark]; dup {
				return nil, fmt.Errorf("parlamentch: protocol: legend lists %q twice", mark)
			}
			p.Totals[mark] = n
			continue
		}

		left, right := l.split(mid)
		rowL, okL := srMember(left)
		rowR, okR := srMember(right)
		if okL || okR {
			lastLeft, lastRight = -1, -1
			if okL {
				p.Rows = append(p.Rows, rowL)
				lastLeft = len(p.Rows) - 1
			}
			if okR {
				p.Rows = append(p.Rows, rowR)
				lastRight = len(p.Rows) - 1
			}
			lastY = l.y
			continue
		}

		// A wrapped surname: a lone cell just below a row whose surname
		// ends in a hyphen, in the same half of the page.
		if lastY-l.y < 16 {
			if len(left) == 1 && len(right) == 0 && continuesSurname(p.Rows, lastLeft) {
				p.Rows[lastLeft].LastName += left[0].text
				continue
			}
			if len(right) == 1 && len(left) == 0 && continuesSurname(p.Rows, lastRight) {
				p.Rows[lastRight].LastName += right[0].text
				continue
			}
		}
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	return p, nil
}

// continuesSurname reports whether rows[i] exists and its surname was cut at
// a hyphen.
func continuesSurname(rows []srRow, i int) bool {
	return i >= 0 && strings.HasSuffix(rows[i].LastName, "-")
}

// check refuses a protocol whose member lines do not account for its legend.
func (p *srProtocol) check() error {
	switch {
	case p.Ref == 0:
		return fmt.Errorf("parlamentch: protocol: no Ref. in the header")
	case p.Business == "":
		return fmt.Errorf("parlamentch: protocol %d: no business number in the header", p.Ref)
	case p.Time.IsZero():
		return fmt.Errorf("parlamentch: protocol %d: no vote time", p.Ref)
	case strings.TrimSpace(p.Subject) == "":
		return fmt.Errorf("parlamentch: protocol %d: no Gegenstand", p.Ref)
	}
	for _, m := range srMarks {
		if _, ok := p.Totals[m]; !ok {
			return fmt.Errorf("parlamentch: protocol %d: legend has no count for %q", p.Ref, m)
		}
	}
	counted := map[string]int{}
	for _, r := range p.Rows {
		counted[r.Mark]++
	}
	for _, m := range srMarks {
		if counted[m] != p.Totals[m] {
			return fmt.Errorf("parlamentch: protocol %d: %d member lines marked %q, legend says %d", p.Ref, counted[m], m, p.Totals[m])
		}
	}
	return nil
}

// srValue is what follows a label on its line, the label's own cell included
// where the gap between them was too narrow to split it off.
func srValue(texts []string, label string) string {
	joined := strings.Join(texts, " ")
	return strings.Join(strings.Fields(strings.TrimPrefix(joined, label)), " ")
}

// srLegend reads a legend line: a mark, its explanation in three languages,
// and the count. The explanation can be missing: on 8761 the President's line
// broke across the page, leaving "P" and its count above the page break and
// the words below it.
func srLegend(texts []string) (mark string, n int, ok bool) {
	if len(texts) < 2 || len(texts) > 3 {
		return "", 0, false
	}
	first := normaliseMark(texts[0])
	if f := strings.Fields(first); len(f) > 1 {
		first = normaliseMark(f[0])
	}
	if !isSRMark(first) {
		return "", 0, false
	}
	n, err := strconv.Atoi(texts[len(texts)-1])
	if err != nil {
		return "", 0, false
	}
	return first, n, true
}

// srMember reads one half of a member line: surname, first name, mark,
// canton.
func srMember(cells []srCell) (srRow, bool) {
	if len(cells) != 4 {
		return srRow{}, false
	}
	mark := normaliseMark(cells[2].text)
	if !isSRMark(mark) || !reSRCanton.MatchString(cells[3].text) {
		return srRow{}, false
	}
	return srRow{LastName: cells[0].text, FirstName: cells[1].text, Mark: mark, Canton: cells[3].text}, true
}

// normaliseMark folds the dashes a generator may draw Nein with into "-".
func normaliseMark(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "−", "–", "—":
		return "-"
	}
	return s
}

// srLine is the glyphs drawn at one height, gathered into cells.
type srLine struct {
	y     float64
	cells []srCell
}

type srCell struct {
	x    float64
	text string
}

func (l srLine) texts() []string {
	out := make([]string, 0, len(l.cells))
	for _, c := range l.cells {
		out = append(out, c.text)
	}
	return out
}

// split divides a line's cells at the page's midline: the member list is two
// tables side by side.
func (l srLine) split(mid float64) (left, right []srCell) {
	for _, c := range l.cells {
		if c.x < mid {
			left = append(left, c)
		} else {
			right = append(right, c)
		}
	}
	return left, right
}

// srMidline is where the right-hand table starts: the x of the leftmost
// fifth cell on any line of eight cells, the shape of a full member line. It
// falls back to the middle of an A4 page.
func srMidline(lines []srLine) float64 {
	mid := math.Inf(1)
	for _, l := range lines {
		if len(l.cells) == 8 && l.cells[4].x < mid {
			mid = l.cells[4].x
		}
	}
	if math.IsInf(mid, 1) {
		return 297.6
	}
	return mid - 1
}

// srLines reads every page's glyphs and gathers them into lines, top to
// bottom, page by page.
func srLines(data []byte) (lines []srLine, err error) {
	// The reader panics on some malformed input rather than returning an
	// error; a protocol it cannot read is a refused vote, not a crashed run.
	defer func() {
		if r := recover(); r != nil {
			lines, err = nil, fmt.Errorf("parlamentch: protocol: unreadable PDF: %v", r)
		}
	}()

	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("parlamentch: protocol: %w", err)
	}
	for i := 1; i <= r.NumPage(); i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		lines = append(lines, glyphLines(page.Content().Text)...)
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("parlamentch: protocol: no text")
	}
	return lines, nil
}

// glyphLines gathers one page's glyphs into lines and cells.
//
// Glyphs whose baselines lie within a point of each other share a line. On a
// line, a glyph starting more than a few points past the end of the one before
// starts a new cell; a space within a name is narrower than that, and the gap
// between columns far wider. The generator ends each run of text with U+FFFD,
// which carries no meaning and is dropped.
func glyphLines(glyphs []pdf.Text) []srLine {
	var ts []pdf.Text
	for _, g := range glyphs {
		if g.S == "�" || g.S == "" {
			continue
		}
		ts = append(ts, g)
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].Y > ts[j].Y })

	var lines []srLine
	for start := 0; start < len(ts); {
		end := start + 1
		for end < len(ts) && ts[start].Y-ts[end].Y < 1 {
			end++
		}
		row := append([]pdf.Text(nil), ts[start:end]...)
		sort.SliceStable(row, func(i, j int) bool { return row[i].X < row[j].X })
		lines = append(lines, srLine{y: ts[start].Y, cells: cellsOf(row)})
		start = end
	}
	return lines
}

// cellsOf splits a line's glyphs, left to right, at the wide gaps.
func cellsOf(row []pdf.Text) []srCell {
	const gap = 6.0
	var (
		cells []srCell
		b     strings.Builder
		x     float64
		right = math.Inf(-1)
	)
	flush := func() {
		if t := strings.Join(strings.Fields(b.String()), " "); t != "" {
			cells = append(cells, srCell{x: x, text: t})
		}
		b.Reset()
	}
	for _, g := range row {
		if g.X-right > gap {
			flush()
			x = g.X
		} else if g.X-right > 0.15*g.FontSize && !strings.HasSuffix(b.String(), " ") && g.S != " " {
			// A word gap the generator drew as a jump rather than a space.
			b.WriteByte(' ')
		}
		b.WriteString(g.S)
		if e := g.X + g.W; e > right {
			right = e
		}
	}
	flush()
	return cells
}
