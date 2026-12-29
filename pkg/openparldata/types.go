package openparldata

// The DTOs below cover only the fields this adapter reads. OpenParlData returns
// considerably more; adding a field here is the cheap part, deciding what it
// means across 20-odd cantons is not.
//
// Every localised field is read in its `_de` form, which requires
// lang_format=flat on the request (see Client.get).

import (
	"bytes"
	"encoding/json"
)

type votingsResponse struct {
	Data []votingDTO `json:"data"`
	Meta meta        `json:"meta"`
}

type meta struct {
	Offset       int  `json:"offset"`
	Limit        int  `json:"limit"`
	TotalRecords int  `json:"total_records"`
	HasMore      bool `json:"has_more"`
}

type votingDTO struct {
	ID         int64  `json:"id"`
	ExternalID string `json:"external_id"`
	BodyKey    string `json:"body_key"`
	Date       string `json:"date"`
	AffairID   *int64 `json:"affair_id"`

	ResultsYes        *int `json:"results_yes"`
	ResultsNo         *int `json:"results_no"`
	ResultsAbstention *int `json:"results_abstention"`
	ResultsAbsent     *int `json:"results_absent"`

	// Decision is frequently null — Kanton Zürich never populates it — and is
	// then derived from the counts.
	Decision *string `json:"decision"`

	TitleDe       *string `json:"title_de"`
	AffairTitleDe *string `json:"affair_title_de"`
	TypeDe        *string `json:"type_de"`
	URLExternalDe *string `json:"url_external_de"`

	// MeaningOfYesDe says what a Ja supported. Kanton Zürich has never filled
	// it as of December 2026.
	MeaningOfYesDe *string `json:"meaning_of_yes_de"`
}

type votesResponse struct {
	Data []voteDTO `json:"data"`
	Meta meta      `json:"meta"`
}

type voteDTO struct {
	ID int64 `json:"id"`

	// Vote is the harmonised value ("yes", "no", "abstention", "absent") and is
	// what this adapter maps from. VoteDisplayDe is the source's own label and
	// varies between bodies — Kanton Zürich says "Enthalten" where Stadt Zürich
	// says "Enthaltung" — so it is only a fallback for values we do not know.
	Vote          string  `json:"vote"`
	VoteDisplayDe *string `json:"vote_display_de"`

	PersonFullname                 *string `json:"person_fullname"`
	PersonPartyDe                  *string `json:"person_party_de"`
	PersonParliamentaryGroupNameDe *string `json:"person_parliamentary_group_name_de"`
}

type affairsResponse struct {
	Data []affairDTO `json:"data"`
}

// UnmarshalJSON accepts both shapes the API serves for this sub-resource.
//
// A voting that has an affair comes back in the documented envelope,
// {"data": [...], "meta": {...}}. A voting that has none comes back as a bare
// [] instead — a correct empty answer in a different shape. Reading only the
// envelope turned that into a decode error on every run, which both logged a
// scary-looking failure for a vote that simply has no business matter and made
// a genuine decoding problem impossible to spot among the noise.
func (r *affairsResponse) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		return json.Unmarshal(trimmed, &r.Data)
	}
	// A named alias, so unmarshalling the envelope does not re-enter this method.
	type envelope affairsResponse
	return json.Unmarshal(b, (*envelope)(r))
}

// affairDTO is fetched separately: affair_number is null inline on a voting,
// so the human-readable business number requires a second call.
type affairDTO struct {
	ID            int64   `json:"id"`
	Number        *string `json:"number"`
	TitleDe       *string `json:"title_de"`
	URLExternalDe *string `json:"url_external_de"`

	// TypeNameDe is the body's own name for the kind of business, e.g.
	// "Vorlage" or "Einzelinitiative". The harmonised field beside it is
	// coarser — it files an Einzelinitiative under "Volksinitiative" — and the
	// distinction that matters here is the body's.
	TypeNameDe *string `json:"type_name_de"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// --- Roster (see members.go) ---
//
// The three listings below are read only by the roster tooling a human runs
// after an election, never by the bot's own run.

type groupsResponse struct {
	Data []groupDTO `json:"data"`
	Meta meta       `json:"meta"`
}

func (r *groupsResponse) pageMeta() meta { return r.Meta }

// groupDTO covers the chamber, its committees and its parliamentary groups
// alike; TypeHarmonized is what tells them apart.
type groupDTO struct {
	ID     int64 `json:"id"`
	Active bool  `json:"active"`

	// TypeHarmonized is OpenParlData's cross-body classification, e.g.
	// "council_legislative" for the chamber itself, "committee" for a
	// Kommission and "parliamentary_group" for a Fraktion. The harmonised
	// value is used rather than the body's own name because that name is
	// "Kantonsrat Zürich" here and something else in every other canton.
	TypeHarmonized string `json:"type_harmonized"`
}

type membershipsResponse struct {
	Data []membershipDTO `json:"data"`
	Meta meta            `json:"meta"`
}

func (r *membershipsResponse) pageMeta() meta { return r.Meta }

type membershipDTO struct {
	PersonID int64 `json:"person_id"`

	// Active reports an open seat: it is true exactly when end_date is null.
	// It is trusted only in combination with the person's own flag — see
	// Client.FetchMembers.
	Active bool `json:"active"`
}

type personsResponse struct {
	Data []personDTO `json:"data"`
	Meta meta        `json:"meta"`
}

func (r *personsResponse) pageMeta() meta { return r.Meta }

type personDTO struct {
	ID       int64  `json:"id"`
	Fullname string `json:"fullname"`
	Active   bool   `json:"active"`

	PartyDe                  *string `json:"party_de"`
	ParliamentaryGroupNameDe *string `json:"parliamentary_group_name_de"`

	// WebsiteParliamentURLDe is the member's page on the parliament's own site.
	// It is the first place a curator looks for a published account, and the
	// only such link the API carries: website_personal is null for every member
	// of Kanton Zürich.
	WebsiteParliamentURLDe *string `json:"website_parliament_url_de"`
}

// --- Authorship (see Client.affairAuthors) ---

type contributorsResponse struct {
	Data []contributorDTO `json:"data"`
	Meta meta             `json:"meta"`
}

// contributorDTO is one entry on an affair's contributor list, which mixes
// people with organisations — the Regierungsrat and its Direktionen file most
// of the chamber's business.
type contributorDTO struct {
	// Type is "person" or "group".
	Type string `json:"type"`

	// RoleHarmonized is "author" for everyone who signed, first or otherwise,
	// so it separates authorship from the other roles but not the first
	// signatory from the co-signatories.
	RoleHarmonized string `json:"role_harmonized"`
	// RoleDe is the body's own label and is the only field that makes that
	// distinction: "Erstunterzeichnerin / Erstunterzeichner" against
	// "Mitunterzeichnerin / Mitunterzeichner".
	RoleDe *string `json:"role_de"`

	Fullname string  `json:"fullname"`
	PartyDe  *string `json:"party_de"`

	// Position orders the signatories as the parliament lists them, first
	// signatory last. Sorting by it keeps a co-signed business reading the same
	// way twice running.
	Position *int `json:"position"`
}

type eventsResponse struct {
	Data []eventDTO `json:"data"`
}

// eventDTO is one entry in a business's history (Ablaufschritte), e.g.
// "Zustimmung mit 170 JA, 1 NEIN, 0 ENTH. (Ablehnung PI)".
type eventDTO struct {
	Date    *string `json:"date"`
	TitleDe *string `json:"title_de"`
}

type meetingsResponse struct {
	Data []meetingDTO `json:"data"`
}

// meetingDTO is a sitting an affair was on the agenda of. An affair can have
// many across years, so BeginDate is what picks the one a vote was taken in.
type meetingDTO struct {
	ID        int64   `json:"id"`
	BeginDate *string `json:"begin_date"`
}

type meetingDocsResponse struct {
	Data []meetingDocDTO `json:"data"`
}

// meetingDocDTO is one document filed against a sitting. CategoryDe is the
// body's own filing label — "Bulletin", "Traktandenliste", "Vorschau" — and is
// what tells them apart; the API serves no extracted text for any of them.
type meetingDocDTO struct {
	CategoryDe *string `json:"category_de"`
	URL        *string `json:"url"`
}
