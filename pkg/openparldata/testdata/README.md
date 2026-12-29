# Recorded OpenParlData responses

Captured from `api.openparldata.ch` for `body_key=ZH` (Kantonsrat Zürich),
covering the twelve most recent votings as of 2026-08-05 and every affair they
belong to.

Each object is pruned to the fields the adapter actually reads. That keeps the
fixtures reviewable — the full member-vote payloads are ~110 KB each — and makes
it obvious which parts of the API this code depends on. Adding a field to the
DTOs in `types.go` means re-recording.

The tests exist so CI never calls the live API: a third-party outage must not
fail the build, and a re-run must not depend on what the Kantonsrat did
yesterday.

To re-record, fetch each URL with `lang_format=flat` and prune to the fields in
`types.go`:

    /v1/votings/?body_key=ZH&sort_by=-date&limit=12&offset=0  -> zh_votings.json
    /v1/votings/<id>/votes?limit=500                          -> zh_votes_<id>.json
    /v1/votings/<id>/affairs                                  -> zh_affairs_<id>.json
    /v1/votings/?body_key=ZH&affair_id=<id>&limit=100         -> zh_votings_affair_<id>.json
    /v1/affairs/<id>/events?limit=100                         -> zh_events_<id>.json

The history entries (`zh_events_*`) were recorded on 2026-12-29.

The roster fixtures behind `FetchMembers` are cut down rather than captured
whole: the real listings run to 46 groups, 913 memberships and 834 persons, and
what the code has to get right is which of them count. The seven person records
kept are five sitting members — including an EDU member who sits with the SVP
and both spellings of "Fraktion SVP" — plus the two cases that have to be
excluded: a seat the parliament never closed, and a former Kantonsrat who now
sits in Bern and is still active as a person.

    /v1/groups/?body_key=ZH&limit=500                         -> zh_groups.json
    /v1/groups/<id>/memberships?limit=500                     -> zh_group_memberships_<id>.json
    /v1/persons/?body_key=ZH&limit=500                        -> zh_persons.json

The summary fixtures are six Vorstösse whose filed texts are laid out each of
the ways `summary.go` has to read — spaced and plain headings, a committee's
filing, a title wrapping over a blank line, a mistyped KR-Nr., a footnote, a
parliamentary initiative over three pages — with every other document of the
business left beside them, so the tests also show which document is chosen.
Eight Vorlagen join them for `credit.go`: six credits and contributions — the
government's motion alone, a committee's after it, a minority's motion before
clause I and after it, a committee footnote falling between two clauses — and a
law and a report, which get no card. Their minutes and debate protocols are left
out but for one beside the motions, to keep the files small. Each document is
cut to the fields `docDTO` reads:

    /v1/affairs/<id>/docs?limit=100                           -> zh_docs_<id>.json

Records are written one per line. These are captured API responses rather than
hand-maintained files, so per-field line breaks cost a reviewable diff and buy
nothing.
