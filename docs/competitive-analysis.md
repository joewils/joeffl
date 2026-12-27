# JoeLog Competitive Analysis

- Date: 2026-12-24
- Scope: GUNTRACK, ArmoryAtlas, and Logbooks for Guns compared with JoeLog
- Companion to: [MARKET.md](../MARKET.md) (market size and pricing model)

## 1. Summary

- **JoeLog's strongest differences are shared collections with roles, custody and
  location history, append-only record versions, and an MCP interface for AI
  assistants.** None of the three competitors describes an MCP interface on the
  pages reviewed.
- **JoeLog's biggest gaps are getting data in and keeping it safe.** It
  can't import an existing spreadsheet, and backup and restore are unfinished.
  Value, condition, and an insurance report were added on 2026-12-24.
- **ArmoryAtlas has the stronger privacy claim.** It says it can't read customer
  records. JoeLog can't say that: most fields are readable by the server.
- **JoeLog should not try to match range logs, ammunition, reloading, or travel
  law.** GUNTRACK and ArmoryAtlas already compete there, and it dilutes JoeLog's
  recordkeeping focus.

## 2. Method and limits

Competitor facts come from each vendor's own website and app store listings, read
on 2026-12-24. No competitor product was installed or tested, so these are
**vendor claims, not verified behavior**. "Not stated" means the pages reviewed
didn't mention it, not that the feature is missing.

JoeLog facts come from the code in this repository. Implemented does not mean
released: see the open gates in [PLAN.md](../PLAN.md).

### Why these three

| Competitor | Why it was chosen |
| --- | --- |
| GUNTRACK | Established collector product with web, mobile, and local desktop editions. |
| ArmoryAtlas | Newer collector product that leads with privacy and mobile use. |
| Logbooks for Guns | Sells to both personal collectors and licensees, and was the reference for JoeLog's original feature list. |

FastBound and Orchid were left out because they mainly sell compliance and
point-of-sale software to dealers. Other collector apps found but not profiled:
GunCollector, My Armory, VaultArm, Arms & Ammo Log, and Arsenal Ledger. Arsenal
Ledger advertises family access and estate tools, so it is worth reviewing next.

## 3. Competitor profiles

### 3.1 GUNTRACK

**Position:** a broad record system for owners, with a choice of cloud or local
storage. Claims more than 40,000 users. The iOS app shows 4.4/5 from 165 ratings.

| Area | Features |
| --- | --- |
| Platforms | Web, iOS, and Android share one cloud account. Separate Windows and macOS edition has no cloud sync. |
| Inventory | Serial, make, model, multiple calibers, purchase details, custom manufacturers and types, accessories, up to 6 HD images per item, receipts, and documents. |
| Value | Amount invested and current value, by category and in total. |
| Use and care | Ammunition, range sessions, rounds fired, maintenance, and malfunctions. |
| Specialist tools | NFA Center and Reloading Center. |
| Estate and sharing | Beneficiaries and record sharing. Shareable "GUNFAX" record packets are listed as coming soon. |
| Export | PDF and Excel. |
| Security | "256-bit encryption" for cloud. AES-256 encrypted local database for desktop, where only the user holds the password. |

**Pricing**

| Edition | Plans |
| --- | --- |
| Web (15-day trial) | 500 MB $29.76/yr, 1 GB $49.70, 2 GB $99.50, 5 GB $199.00, 10 GB $479.90. All plans have the same features. |
| Mobile | Free, with the same account as web. |
| Desktop (10-day trial) | 25 firearms $39.99/yr, 100 firearms $99.99, unlimited $149.99. |

**Strengths:** breadth, a real local-only option, and a long track record.
**Weaknesses:** storage gets expensive quickly, desktop and cloud don't sync, and
the pages reviewed don't describe member roles or a tamper-evident history.

### 3.2 ArmoryAtlas

**Position:** a private, mobile-first companion for active shooters and travelers.
The iOS app shows 3.7/5, but from only 3 ratings.

| Area | Features |
| --- | --- |
| Platforms | iOS, Android, and web, with offline use and sync. |
| Data entry | CSV import, UPC barcode scanning, catalog lookup, and AI receipt reading with approval before saving. |
| Inventory | Firearms, ammunition lots, accessories, NFA fields, storage locations, and linked documents. |
| Value | Purchase price, current value, and depreciation trends. |
| Use and care | Round counts, maintenance reminders, range sessions, AI target analysis, and reloading. |
| Travel | Permit reciprocity, route checks, and law summaries for 50 states and D.C. |
| Estate and sharing | Executor access (Premium) and shared access for trusted contacts. |
| Export | CSV, plus insurance, estate, and audit PDFs. |
| Security | Zero-knowledge encryption on the device. States that staff can't read records and a forgotten master password can't be recovered. |

**Pricing**

| Plan | Price | Limits |
| --- | --- | --- |
| Free | $0 | 3 firearms, 1 accessory, 2 ammunition types, 1 range session. |
| Premium (7-day trial) | $5.99/mo or $49.99/yr, promotional. Listed regular price is $9.99/mo or $99.99/yr. | Unlimited inventory and all advanced features. |

**Strengths:** the clearest privacy story, fast data entry, and executor access.
**Weaknesses:** a very small free plan and a wide feature set to maintain. Its own
pages also disagree: `/trust` calls it a cloud-only service, while `/plans` says
cloud sync is optional.

### 3.3 Logbooks for Guns

**Position:** electronic bound-book software for licensees, plus a low-cost
personal plan. States that it has operated since 2011, was built by a licensed
dealer, and has logged more than 1 million firearms.

| Area | Features |
| --- | --- |
| Platforms | Responsive web, tuned for iPad. No app. |
| Data entry | CSV and ATF ASCII import, cloning, autocomplete, and contact autofill. |
| Bound book | Unlimited books, correction history (original, new, who, when, why), and ATF-style PDF. |
| Form 4473 | Electronic form, signatures, NICS tracking, and multiple-sale alerts. |
| Audits | Physical inventory audit, barcode labels, and read-only inspector access. |
| Value | Purchase and sale amounts, profit reports, and insurance reporting. |
| Integration | REST API and signed webhooks on higher plans. |
| Export | PDF, CSV, JSON, XML, and ATF ASCII. |
| Security | AES-256 for sensitive fields, 2FA, US-only hosting, and hourly backups. |

**Pricing** (30-day trial, no card required)

| Plan | Price |
| --- | --- |
| Personal | $3/mo or $30/yr, unlimited records |
| Collector (Type 03) | $30/mo or $300/yr |
| Dealer (Type 01/02) | $8 to $130/mo by annual acquisitions |
| Manufacturer or importer | $60/mo or $660/yr |

**Strengths:** regulatory depth, import and export, and published backup practices.
**Weaknesses:** built for dealers rather than families. Sub-user accounts are
described as Enterprise only. Document uploads are listed for the Collector plan
but not the Personal plan. The site also disagrees on which plan suits a Type 03
collector: the FAQ says Personal at $3/mo, the pricing page says Collector at $30/mo.

> ATF does not certify software vendors, as this vendor's own FAQ notes. Its
> compliance statements are self-declared.

## 4. Feature comparison

**Yes** = available or claimed. **Partial** = limited, explained in the note.
**No** = absent, from JoeLog's code or the vendor's own description. **—** = not stated.

| Capability | JoeLog | GUNTRACK | ArmoryAtlas | Logbooks |
| --- | --- | --- | --- | --- |
| **Getting started** | | | | |
| Record import (CSV) | No | — | Yes | Yes |
| UPC or receipt scanning | No | — | Yes | — |
| Clone a record | Yes | — | — | Yes |
| **Inventory** | | | | |
| Photos and documents | Yes, paid plans | Yes | Yes | Partial, by plan |
| Purchase price | Yes | Yes | Yes | Yes |
| Current value | Yes | Yes | Yes | — |
| Condition or general notes | Yes | Yes | Yes | — |
| Accessories and ammunition | No | Yes | Yes | — |
| Maintenance and range logs | No | Yes | Yes | — |
| NFA records | Partial, book category only | Yes | Yes | Partial, by plan |
| **Custody and sharing** | | | | |
| Storage locations | Yes, nested | Partial, ammunition | Yes | — |
| Who has it now, with history | Yes | — | — | — |
| Shared access with roles | Yes, 5 roles | Partial, record sharing | Partial, trusted contacts | Partial, Enterprise |
| Executor or beneficiary feature | Partial, general roles only | Yes | Yes | — |
| **Record integrity** | | | | |
| Correction history with reasons | Yes | — | Partial, version history | Yes |
| Hash-chained audit log | Yes | — | — | — |
| Physical inventory audit | Yes | — | — | Yes |
| Time-limited inspector access | Yes | — | — | Partial, read-only access |
| **Reports** | | | | |
| CSV and PDF export | Yes | Partial, Excel and PDF | Yes | Yes |
| Insurance report with values | Yes, paid plans | Partial, PDF reports | Yes | Yes |
| **Platform** | | | | |
| Native mobile app | No | Yes | Yes | No |
| Offline or local-only use | No | Yes, desktop | Yes, offline | No |
| Vendor can't read records | No | Yes, desktop only | Yes | — |
| AI assistant access (MCP) | Yes, off by default | — | — | Partial, REST API |
| Source code available | Yes, once the repo is public | — | — | — |

JoeLog's bound-book and Form 4473 features are implemented but still need legal
and compliance review. **JoeLog must not be marketed as ATF compliant**, so it
can't yet compete with Logbooks for Guns for licensees.

## 5. Price comparison

| Need | JoeLog (home page) | GUNTRACK web | ArmoryAtlas | Logbooks |
| --- | --- | --- | --- | --- |
| Free plan | Unlimited records in beta, no uploads | Trial only | 3 firearms | Trial only |
| Entry paid plan, per year | $24, 250 MB | $29.76, 500 MB | $49.99 promotional | $30 |
| 10 GB of files, per year | $108 | $479.90 | Limit not stated | Not stated |

- Collector at $24 is the lowest entry price here, but includes half of GUNTRACK's
  entry storage and lacks import.
- Collector+ at $108 is well below GUNTRACK's price for the same storage, and adds
  collaboration.
- JoeLog's paid plans can't be bought yet. Billing has not been started.

## 6. Where JoeLog stands

### Advantages to lead with

1. **Shared collections.** Owner, admin, collaborator, guest, and inspector roles,
   across any number of collections.
2. **Custody history.** Records where each firearm is, who has it, and when that
   changed. No competitor reviewed describes an equivalent.
3. **Trustworthy history.** Corrections never overwrite, and audit events are chained.
4. **AI assistant access.** Scoped, revocable, and confirmed before major changes.
5. **Open to inspection.** Published source helps with privacy-minded buyers.

### Gaps to close

| Priority | Gap | Why it matters | Relative size |
| --- | --- | --- | --- |
| 1 | Backup and tested restore | Losing records would end trust. Logbooks publishes an hourly schedule. Already a launch blocker in PLAN.md. | Large |
| 2 | CSV import | Without it, serious collectors must retype everything. Both ArmoryAtlas and Logbooks offer it. | Medium |
| 3 | Current value, condition, and notes | **Built 2026-12-24**, awaiting release. | Done |
| 4 | Insurance report with photos, price, and value | **Built 2026-12-24**, awaiting release. | Done |
| 5 | Executor access | JoeLog already has roles. A guided, delayed-access flow would support its family message. | Medium |
| 6 | Installable web app with offline viewing | GUNTRACK and ArmoryAtlas have native apps that suit use at the safe. | Medium |

Client-side encryption deserves separate research. It would answer ArmoryAtlas
directly, but conflicts with server-side search, reports, sharing, and MCP. An
encrypted-documents-only option may be a workable middle ground.

### Not recommended

Range logs, ballistics, reloading, travel law, and a shop. They add upkeep, and
in the case of travel law legal risk, without strengthening JoeLog's core.

## 7. Suggested positioning

> **The shared, permanent record for a family firearm collection.** Know what you
> own, where it is, who has it, and what changed.

| Against | Message |
| --- | --- |
| GUNTRACK | Built for families, not one login. Shared roles and custody history. |
| ArmoryAtlas | A focused record rather than a range and travel app. Don't compete on encryption claims. |
| Logbooks for Guns | Designed for private collections first. Make no compliance comparison. |

## 8. Issues found in JoeLog's own materials

1. **Fixed 2026-12-24: the home page promised features that don't exist.** It
   mentioned "condition notes", "valuations", and insurance reports. Those features have
   now been built. See the [valuation and insurance plan](valuation-insurance-plan.md).
2. **Prices disagree.** The home page lists $24 and $108 per year. MARKET.md models
   $30 and $100, and its revenue scenarios depend on those figures.

## 9. Next steps

1. Release the features in the [valuation and insurance plan](valuation-insurance-plan.md).
2. Try all three competitors with the same 10-firearm sample, and record setup time,
   import results, and report quality. GUNTRACK and Logbooks offer trials without a card.
3. Ask collectors in the MARKET.md interviews to rank import, valuation, sharing,
   and encryption.
4. Review Arsenal Ledger, the closest match found for family access.
5. Refresh this document quarterly. GUNTRACK and ArmoryAtlas both shipped app
   releases between September and November 2026.

## 10. Sources

All read on 2026-12-24.

- GUNTRACK: [home](https://www.guntrack.app/), [features](https://www.guntrack.app/features/),
  [pricing](https://www.guntrack.app/pricing/), [desktop edition](https://www.guntrack.io/),
  [App Store](https://apps.apple.com/us/app/guntrack/id1436894227),
  [Microsoft Store](https://apps.microsoft.com/detail/xp8957d54t4880) (search excerpt only)
- ArmoryAtlas: [home](https://www.armoryatlas.com/), [features](https://www.armoryatlas.com/features),
  [plans](https://www.armoryatlas.com/plans), [trust](https://www.armoryatlas.com/trust),
  [app comparison](https://www.armoryatlas.com/guides/firearm-inventory-app) (written by ArmoryAtlas),
  [App Store](https://apps.apple.com/us/app/armory-atlas-gun-inventory/id6751917502)
- Logbooks for Guns: [home](https://www.logbooksforguns.com/), [features](https://www.logbooksforguns.com/features),
  [pricing](https://www.logbooksforguns.com/purchase), [FAQ](https://www.logbooksforguns.com/faq)
- Arsenal Ledger: [features](https://arsenalledger.com/features) (search excerpt only)
- JoeLog: `internal/inventory/records.go`, `internal/reports/exports.go`,
  `internal/entitlements/entitlements.go`, `internal/organizations/roles.go`,
  `internal/web/templates/welcome.html`, [PLAN.md](../PLAN.md), [headless-mcp.md](headless-mcp.md)
