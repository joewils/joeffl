# JoeLog Valuation, Condition, Notes, and Insurance Report Plan

- Status: Implemented 2026-12-24, awaiting release
- Date: 2026-12-24
- Scope: Private collection records. Not part of regulated bound-book records.
- Origin: Gaps 3 and 4 in the [competitive analysis](competitive-analysis.md)

## 1. Outcomes

A collection owner can:

1. Record what a firearm is worth, when, and on what basis, and see how that changed.
2. Record its condition and keep general notes.
3. Generate one insurance report for the whole collection with photos, purchase
   price, value, and totals.

**Not included:** automatic pricing, market data feeds, depreciation, currencies
other than USD, accessories, ammunition, and sending reports to an insurer. JoeLog
records values that users supply. It does not appraise.

## 2. Decisions

All five were approved on 2026-12-24.

| # | Question | Decision |
| --- | --- | --- |
| 1 | Who can see prices and values? | Owner, admin, and collaborator. Hide them from guests and inspectors. |
| 2 | Which plans get the new fields? | All plans. They are basic record data, and Starter can already export CSV. |
| 3 | Which plans get the insurance report? | Collector and Collector+, like other PDF reports. |
| 4 | What does the report cover? | The whole collection by default, or one book. |
| 5 | Can old notes be erased? | No. Keep every version, like the rest of the record, and say so beside the field. |

## 3. Constraints from the current code

- **Keep these fields out of `firearm_record_versions`.** That table is the
  regulated acquisition and disposition history
  ([ADR 0002](adr/0002-regulated-record-versioning.md)). A new appraisal must not
  look like a bound-book correction. Possession tracking set this precedent.
- **Bound-book exports must not change.** Their output is locked by golden fixtures.
- **Guests can currently read prices through MCP.** `redactPossessionRecord` hides
  only location fields, and `toRecordDTO` returns purchase and sale prices. The
  website shows a price only in the correction form. Fix this first (phase 0).
- **Reports are limited to one book.** `report_runs.book_id` is `NOT NULL`, and the
  report queries use inner joins to `bound_books`.
- **New report kinds need a migration**, because `report_runs_kind_check` lists them.
- **Reports are generated during the web request and stored in MariaDB**
  (`content LONGBLOB`). Photo reports need a firm size limit.
- **The report service can't read attachments.** `reports.NewService` has no object
  store, and `documents.Download` writes one audit event per file.
- **PDF text uses a built-in Helvetica font**, which can't print all Unicode text.
  Free-form notes make that visible.

## 4. Data model

One migration, `00012_firearm_valuation_condition.sql`, adds two append-only tables
and updates `report_runs`. Both tables follow existing conventions: `organization_id`
in every key, composite foreign keys, `CHECK` constraints, and triggers that block
updates and deletes.

### `firearm_profile_versions`: condition and notes

| Column | Rule |
| --- | --- |
| `organization_id`, `firearm_id`, `version` | Primary key. The highest version is current. |
| `condition_grade` | Optional. See the list below. |
| `condition_notes` | Optional, up to 2,000 characters. |
| `notes` | Optional, up to 4,000 characters. |
| `created_by_user_id`, `created_at` | Required. |

Grades: `new`, `excellent`, `very_good`, `good`, `fair`, `poor`. These are plain
labels chosen by the user. The interface must not present them as NRA grades or as
an appraisal.

No row means nothing has been recorded, so no backfill is needed. An update sends the
version it was based on. Inserting the next version then fails if someone else saved
first, and the user is asked to reload.

### `firearm_valuations`: value over time

| Column | Rule |
| --- | --- |
| `organization_id`, `id` | Primary key. |
| `firearm_id` | Required. |
| `amount_cents` | 0 or more, in USD. Empty only when the entry withdraws an earlier one. |
| `basis` | `owner_estimate`, `professional_appraisal`, `market_comparison`, or `insurer_agreed`. |
| `valued_on` | Required date, not in the future. |
| `source` | Optional appraiser or reference, up to 200 characters. Required for a professional appraisal. |
| `document_id` | Optional attachment on the same firearm. |
| `corrects_valuation_id` | Optional earlier entry this one replaces. Unique, so an entry can be corrected once. |
| `created_by_user_id`, `created_at` | Required. |

The current value is the entry that hasn't been corrected with the latest
`valued_on`, then the latest `created_at`. The service must check that a linked
document and a corrected entry belong to the same firearm.

### `report_runs`

- Add `insurance_inventory` to the allowed kinds.
- Allow `book_id` to be null only for that kind, enforced with a `CHECK`.
- Change report list and download queries to left joins, and show "All books".

The down migration must refuse to run if either new table has rows or an insurance
report exists, so a rollback can't silently destroy customer records.

## 5. Service rules

New file `internal/inventory/profile.go`:

- `UpdateProfile`, `ProfileHistory`, `RecordValuation`, and `ValuationHistory`.
  `RecordValuation` also corrects or withdraws an earlier entry.
- Hide general notes from guests. They can see condition and condition notes.
- Require `CanWriteInventory()` to write. Add `Role.CanViewFinancials()` for owner,
  admin, and collaborator, and use it for prices and values everywhere.
- Lock the firearm record and append the audit event in the same transaction.
- Audit events hold IDs, the version, and the names of changed fields. **Never copy
  notes or amounts into the audit log.**
- Allow edits after disposition, since a claim or estate question can come later.
- Cloning a record copies none of these fields.

Add current value, condition, and notes to record reads with one query per page, not
one per firearm. The existing 10,000-record performance test must still pass.

## 6. Interface

**Record page:** a "Condition and value" section showing current grade, notes, value,
basis, and date, with an update form, an add-valuation form, and history. Show
"Not recorded" rather than $0 for missing values.

**Notes field help text:** "Earlier versions are kept. Don't enter safe combinations
or passwords."

**Inventory list:** no new columns at first. Add an optional "No value recorded"
filter so owners can find gaps before running a report.

**Reports page:** an "Insurance report" form with scope, include photos, and include
location. Location is off by default because the file may leave the user's control.

**MCP:** add `inventory_profile_update`, `inventory_valuation_record`, and
`inventory_valuation_history`. Reuse the inventory and history scopes, and add
`insurance_inventory` to `report_request`. Update the scope descriptions on the
consent page, which don't mention financial data, and regenerate the MCP help.

## 7. Insurance report

PDF, format version `joelog-insurance-inventory-v1`.

1. **Summary page:** collection name, date, scope, number of firearms, total recorded
   value, total purchase price, and how many firearms lack each.
2. **One entry per firearm:** photo, make, model, serial, caliber, type, acquisition
   date, purchase price, current value with basis and date, condition, and condition
   notes. List attached document filenames. Leave out general notes because they may
   be private.
3. **Every page:** page number and "Values are supplied by the owner. JoeLog does not
   appraise firearms or provide insurance."

Rules:

- Leave out disposed firearms. **Include lost and stolen ones, clearly marked,**
  because that is when a claim happens.
- Never use purchase price in place of a missing value.
- Mark values older than 3 years as "may be out of date".

### Photos

- Use the newest JPEG or PNG on each firearm. Choosing a cover photo can come later.
- Pass a small photo-reader interface to the report service. Check each file's
  SHA-256 as `Download` does, and write one audit event for the whole report.
- Reject images over 40 megapixels before decoding. Apply EXIF rotation, scale the
  long edge to 600 pixels, and re-encode as JPEG. Re-encoding also removes GPS data.
- Print "Photo unavailable" if one photo fails, rather than failing the report.
- Limit the PDF to 12 MB. If it would be larger, stop with a message suggesting one
  book or no photos. Don't silently leave photos out. The limit drops automatically
  if the database's `max_allowed_packet` is lower.

### Data export

Release `joelog-collection-inventory-v2` for CSV and JSON with purchase price, value,
basis, value date, condition, and both notes fields. Starter keeps CSV access, so every
user can take out what they put in. In CSV, guard text that starts with `=`, `+`, `-`,
or `@` so a spreadsheet doesn't run it as a formula.

## 8. Phases

Each phase can be released separately.

| Phase | Work | Done when |
| --- | --- | --- |
| 0. Price privacy | `CanViewFinancials()`, applied to record and history reads on the web and MCP. | A guest can't get a price from any route or tool. |
| 1. Data and services | Migration, inventory services, roles, and audit events. | Service tests pass against MariaDB. |
| 2. Record page and export | Forms, history, filter, and collection export v2. | A user can record, correct, view, and export all fields. |
| 3. Insurance report | Whole-collection scope, photos, PDF, and plan check. | A demo collection produces a correct report within the size limit. |
| 4. MCP and launch copy | Tools, consent text, help, demo data, privacy page, and home page. | `mcp-help-gen -check` passes and marketing matches the product. |

Phase 3 depends on 1. Phase 4 depends on 2 and 3. Phase 0 fixes an existing problem
and should ship first, even if the rest waits.

**Home page copy:** updated to describe condition, value, and the insurance report.
Deploy it together with these features, not before.

## 9. Tests

- **Privacy:** each role against record reads, history, reports, and MCP tools.
- **Isolation:** another collection's firearm, document, or valuation ID is rejected.
- **History:** updates and deletes are blocked by triggers. Simultaneous edits produce
  one success and one conflict.
- **Current value:** backdated entries, corrections, and two entries on one date.
- **Regulated records:** saving a value or note leaves the record version and
  bound-book fixtures unchanged.
- **Report:** totals with missing values, lost and disposed firearms, multiple books,
  long and non-English text, no photos, corrupt photos, rotated photos, and the size limit.
- **Export:** every new field appears, and formula-like notes are neutralized.
- **Migration:** upgrade from version 11 with existing data, and a refused down migration.
- **Accessibility:** the existing axe checks cover the new forms.

## 10. Results and known limits

- A report with 45 separate 12-megapixel photos took 9 seconds on an Apple silicon
  Mac. Shared hosting will be slower. The web request finishes the report even if a
  proxy stops waiting, and it then appears on the Reports page.
- Guests can't open attachments, including photos, because a receipt or appraisal
  can show a price. This was added on 2026-12-26.
- The report font covers Latin, Greek, and Cyrillic. Chinese, Japanese, and Korean
  text and emoji print as boxes. CSV and JSON exports keep the original text.
- The PDF collection inventory layout is unchanged. New fields are in CSV and JSON.

## 11. Risks

| Risk | Response |
| --- | --- |
| Values make a stolen account more damaging. | Hide them from guests, keep them out of logs and audit events, and encourage MFA. |
| Users treat the report as an appraisal or proof of coverage. | Show basis and date on every value, and the disclaimer on every page. |
| Report generation is slow or uses too much memory. | Process one photo at a time and measure with 120 demo firearms. Move to a background worker if it exceeds the proxy timeout. |
| Stored reports increase the database size. | Enforce the size limit now, and review retention once usage is known. |
| Production needs the migration before the new binary starts. | Follow the existing controlled migration step in [DEPLOYMENT.md](../DEPLOYMENT.md). |
| Backup and restore are not finished. | Doesn't block building this, but remains a launch blocker in [PLAN.md](../PLAN.md). |
