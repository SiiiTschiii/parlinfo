// latency_probe writes, for every business either federal chamber voted on in
// the last days, the statuses and resolutions parlament.ch holds for it, as
// latency lines (see package latency). Run beside the bot on each of its
// scheduled runs, the first run whose log shows a business's next status is
// when it was published (#201). It also draws each business's card, which
// logs where the status recorded since the vote differs from the rule's next
// step (event=rule). It reads only; it posts and stores nothing.
//
// Usage:
//
//	go run ./cmd/latency_probe [-days 3] [-n 100]
package main

import (
	"flag"
	"log"
	"time"

	"github.com/siiitschiii/parlinfo/pkg/config"
	"github.com/siiitschiii/parlinfo/pkg/parlamentch"
)

func main() {
	days := flag.Int("days", 3, "businesses voted on in the last this many days")
	n := flag.Int("n", 100, "latest votes per chamber to read")
	flag.Parse()
	window := time.Duration(*days) * 24 * time.Hour

	failed := false
	for _, key := range []string{config.NationalratKey, config.StaenderatKey} {
		j, err := config.LookupJurisdiction(key)
		if err != nil {
			log.Fatal(err)
		}
		var client *parlamentch.Client
		switch src := j.NewSource().(type) {
		case *parlamentch.Client:
			client = src
		case *parlamentch.Staenderat:
			client = src.Client()
		default:
			log.Fatalf("%s: unexpected source %T", key, src)
		}
		if err := parlamentch.LogRecentBusiness(j.NewSource(), client, *n, window); err != nil {
			// One chamber's failure must not hide the other's lines.
			log.Printf("⚠️  latency probe, %s: %v", key, err)
			failed = true
		}
		if err := parlamentch.LogRecentRules(j.NewSource(), *n, window); err != nil {
			log.Printf("⚠️  latency probe, %s rules: %v", key, err)
			failed = true
		}
	}
	if failed {
		log.Fatal("latency probe incomplete")
	}
}
