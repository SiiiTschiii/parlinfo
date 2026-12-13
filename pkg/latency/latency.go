// Package latency writes one-line records of when the bot first saw a piece
// of a parliament's publication, so that how long each piece takes to appear
// can be read off the GitHub Actions logs instead of being guessed.
//
// Nothing is stored: each run prints its lines, Actions keeps the logs for 90
// days, and the earliest line for a vote or a status is when it was first
// seen. To collect them:
//
//	gh run list -w bot-chparl.yml -L 500 --json databaseId -q '.[].databaseId' |
//	  xargs -n1 gh run view --log | grep -o 'latency .*'
//
// A line is "latency event=<event>" followed by key=value pairs in the order
// given, times in UTC as RFC 3339, durations in whole minutes, and values with
// spaces quoted.
package latency

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// Out is where lines go; tests point it elsewhere.
var Out io.Writer = os.Stdout

// Now is the clock lines are stamped with; tests fix it.
var Now = time.Now

// Log writes one line for event, stamped seen=<now>, with kv as alternating
// keys and values. A zero time is written as "-", so a missing piece reads as
// missing rather than as the year 1.
func Log(event string, kv ...any) {
	// A line lost to a broken stdout is no reason to fail a run.
	_, _ = fmt.Fprintln(Out, Line(event, kv...))
}

// Line is the line Log writes.
func Line(event string, kv ...any) string {
	var b strings.Builder
	b.WriteString("latency event=")
	b.WriteString(event)
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, " %v=%s", kv[i], value(kv[i+1]))
	}
	fmt.Fprintf(&b, " seen=%s", value(Now()))
	return b.String()
}

func value(v any) string {
	switch x := v.(type) {
	case time.Time:
		if x.IsZero() {
			return "-"
		}
		return x.UTC().Format(time.RFC3339)
	case time.Duration:
		return strconv.Itoa(int(x.Round(time.Minute)/time.Minute)) + "m"
	case string:
		if x == "" {
			return "-"
		}
		if strings.ContainsAny(x, " \t\n\"=") {
			return strconv.Quote(x)
		}
		return x
	default:
		return fmt.Sprint(x)
	}
}
