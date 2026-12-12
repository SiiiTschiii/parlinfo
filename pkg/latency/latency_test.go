package latency

import (
	"testing"
	"time"
)

func TestLine(t *testing.T) {
	zurich, _ := time.LoadLocation("Europe/Zurich")
	Now = func() time.Time { return time.Date(2026, 12, 18, 9, 5, 0, 0, time.UTC) }
	t.Cleanup(func() { Now = time.Now })

	got := Line("posted",
		"vote", "sr-52-8761",
		"voted", time.Date(2026, 12, 10, 10, 10, 0, 0, zurich),
		"status", "In Kommission des Nationalrats",
		"protocol", time.Time{},
		"lag", 89*time.Second,
		"empty", "",
	)
	want := `latency event=posted vote=sr-52-8761 voted=2026-12-10T09:10:00Z status="In Kommission des Nationalrats" protocol=- lag=1m empty=- seen=2026-12-18T09:05:00Z`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
