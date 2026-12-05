package parlamentch

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// decreeTitle names the decree a vote was on, for a business that serves no
// bill titles, in the post's language: "Voranschlag 2027" for "1. Bundesbeschluss
// Ia über den Voranschlag für das Jahr 2027". It returns "" when the Bulletin's
// heading cannot be put into that language.
//
// The heading is shortened rather than printed whole because it is a card's
// heading, and "Bundesbeschluss Ia über den" says nothing the reader needs:
// every decree of the business is a Bundesbeschluss, and the letters are the
// Federal Council's numbering, printed nowhere the reader will look.
func decreeTitle(l votes.Language, heading map[votes.Language]string) string {
	switch l.OrGerman() {
	case votes.German:
		return shortGerman(heading[votes.German])
	case votes.French:
		return shortFrench(heading[votes.French])
	case votes.Italian:
		return italianDecree(shortGerman(heading[votes.German]))
	}
	return ""
}

var (
	germanDecreeRE = regexp.MustCompile(`^Bundesbeschluss(?: [IVX]+[a-z]?)? über (?:den |die |das )?`)
	germanYearRE   = regexp.MustCompile(` für das Jahr (\d{4})`)
	frenchDecreeRE = regexp.MustCompile(`^Arrêté fédéral(?: [IVX]+[a-z]?)? (?:concernant|sur|relatif à|relatif au|relatif aux) (?:le |la |les |l'|l’)?`)
	frenchYearRE   = regexp.MustCompile(` pour l(?:'|’)année (\d{4})`)
)

// shortGerman drops the act's name from a Bundesbeschluss heading and the
// "für das Jahr" from its year. Other acts keep their name, which is their
// subject: "Bundesgesetz über die Tabakprodukte".
func shortGerman(h string) string {
	h = strings.TrimSpace(h)
	if !germanDecreeRE.MatchString(h) {
		return h
	}
	h = germanDecreeRE.ReplaceAllString(h, "")
	return upperFirst(germanYearRE.ReplaceAllString(h, " $1"))
}

// shortFrench is shortGerman for the French heading: "Arrêté fédéral Ia
// concernant le budget pour l'année 2027" becomes "Budget 2027".
func shortFrench(h string) string {
	h = strings.TrimSpace(h)
	if !frenchDecreeRE.MatchString(h) {
		return h
	}
	h = frenchDecreeRE.ReplaceAllString(h, "")
	return upperFirst(frenchYearRE.ReplaceAllString(h, " $1"))
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// italianDecrees names the budget decrees in Italian. The Bulletin is printed
// in German and French only, so an Italian post has no heading to shorten; it
// gets these for the decrees that come back every year, in the Federal
// Finance Administration's own Italian, and the fallback for anything else.
var italianDecrees = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`^Voranschlag (\d{4})$`), "Preventivo $1"},                                                                                          //nolint:misspell // Italian
	{regexp.MustCompile(`^Nachtrag ([IVX]+) zum Voranschlag (\d{4})$`), "Aggiunta $1 al preventivo $2"},                                                     //nolint:misspell // Italian
	{regexp.MustCompile(`^Planungsgrössen im Voranschlag (\d{4})$`), "Grandezze di pianificazione nel preventivo $1"},                                       //nolint:misspell // Italian
	{regexp.MustCompile(`^Planungsgrössen im Nachtrag ([IVX]+) zum Voranschlag (\d{4})$`), "Grandezze di pianificazione nell’aggiunta $1 al preventivo $2"}, //nolint:misspell // Italian
	{regexp.MustCompile(`^Finanzplan für die Jahre (\d{4}-\d{4})$`), "Piano finanziario $1"},
	{regexp.MustCompile(`^Entnahmen aus dem Bahninfrastrukturfonds (\d{4})$`), "Prelievi dal Fondo per l’infrastruttura ferroviaria $1"},
	{regexp.MustCompile(`^Entnahmen aus dem Nationalstrassen- und Agglomerationsverkehrsfonds (\d{4})$`), "Prelievi dal Fondo per le strade nazionali e il traffico d’agglomerato $1"},
}

func italianDecree(german string) string {
	for _, d := range italianDecrees {
		if d.re.MatchString(german) {
			return d.re.ReplaceAllString(german, d.repl)
		}
	}
	return ""
}

// billFallback names a decree by the number the business gives it, where no
// title can be had: "Vorlage 2". It is less than a title, but it tells the
// votes of one business apart, which a bare "Gesamtabstimmung" on each did not.
func billFallback(l votes.Language, bill int64) string {
	return fmt.Sprintf(billLabels[l.OrGerman()], bill)
}

var billLabels = map[votes.Language]string{
	votes.German:  "Vorlage %d",
	votes.French:  "Projet %d",
	votes.Italian: "Disegno %d",
}
