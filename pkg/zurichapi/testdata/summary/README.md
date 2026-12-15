# Recorded PARIS responses for the summary card

Captured from `www.gemeinderat-zuerich.ch` in December 2026, for
`summary_test.go` and `weisung_test.go`. The tests serve them through a stub
transport, so CI never calls PARIS.

- `geschaeft_<year>_<nr>.xml` — the Geschäft record, unpruned, as
  `/api/geschaeft/searchdetails/?q=grnr adj "<year>/<nr>"` returns it. Six
  Vorstösse and four Weisungen (2025/611, 2026/117, 2026/186, 2026/255).
- `sitzungen_<day>.xml` — the sittings held that day, as
  `/api/sitzung/searchdetails/?q=sitzungsdatum_start >= "<day> 00:00:00" and
  sitzungsdatum_start <= "<day> 23:59:59"` returns them, pruned to each
  sitting's title, date and documents (and, for 11.11.2026, one agenda item,
  whose documents the adapter must not take for the sitting's).
- `protocol_<File ID>.pdf` — a sitting's Beschlussprotokoll, as
  `/dokumente/<File ID>` serves it, with the newline before `%PDF-` that the
  reader has to be helped past. Only the protocols the tests read are kept;
  the "substanziell" ones are not.
- `weisung_<File ID>.pdf` — a Weisung as the Stadtrat submitted it, served the
  same way.

| Weisung | Business | Case |
|---|---|---|
| `7de453b4…` | 2026/117 | a section on the purpose |
| `1af32322…` | 2025/611 | the same, its glyphs without widths, all on one spot |
| `cf674a16…` | 2026/186 | no such section: the motion is quoted |
| `02f99c02…` | 2026/255 | a motion that only takes note: no card |

The four protocols between them hold every case the adapter has to get right:

| Protocol | Sitting | Business | Case |
|---|---|---|---|
| `40b35bf1…` | 10.09.2025 | 2025/396 | a list with a symbol font's bullet, of unknown shape: no card |
| | | 2025/399 | a demand over a page break |
| | | 2025/400 | a dash list (U+F02D) over a page break |
| `f49ea895…` | 26.11.2025 | 2025/555 | umlauts drawn as a letter and a combining mark |
| `f5fb2454…` | 11.11.2026, 21st | 2026/625 | a demand over a page break |
| `1b855b64…` | 11.11.2026, 22nd | 2026/634 | listed only in the day's second sitting |
