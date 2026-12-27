# JoeLog

**A private, shared record for family firearm collections.** Track what you own,
where it is, who has it, and what it's worth.

[joelog.com](https://joelog.com) · [Features](#features) · [Quick start](#quick-start) · [Self-hosting](#self-hosting) · [License](#license)

![JoeLog collection overview showing firearms on hand, away from storage, and reported lost](internal/web/static/images/preview/overview-desktop.png)

> [!IMPORTANT]
> **JoeLog is not an ATF-compliant bound book and must not be used as one.** Its
> bound-book and Form 4473 features are unapproved drafts. See
> [Project status](#project-status).

## Features

- **Records:** serial number, make, model, caliber, purchase details, condition,
  notes, and value over time.
- **Custody:** where each firearm is stored, who has it now, and every earlier move.
- **Photos and documents:** receipts, appraisals, and pictures kept with the firearm
  they describe.
- **Sharing:** owner, admin, collaborator, guest, and inspector roles. Guests can't
  see prices, values, notes, locations, or attachments.
- **History:** corrections add a new version instead of overwriting the old one, and
  a hash-chained audit log makes later changes detectable.
- **Reports:** insurance report with photos and totals, inventory exports in CSV,
  JSON, and PDF, barcode labels, and physical inventory audits.
- **AI assistants:** an optional [MCP server](docs/headless-mcp.md) with per-collection
  consent, limited permissions, and connections you can revoke.

JoeLog doesn't appraise firearms, scan uploads for malware, or import spreadsheets.

## Quick start

You need Go 1.25.13 or newer, Node.js 20 or newer, and Docker with Compose.

```sh
git clone https://github.com/joewils/joeffl.git
cd joeffl
make setup
make dev
```

Open <http://localhost:8080> and sign in with one of the sample accounts. They all
use the password `LongP@ssw0rd`.

| Account | Role in the sample collection |
| --- | --- |
| `joe@example.com` | Owner |
| `dana@example.com` | Admin |
| `amy@example.com` | Collaborator |
| `gary@example.com` | Guest |
| `ivan@example.com` | Inspector |

`make dev` starts a temporary MariaDB 11.8 container and **deletes its data when you
stop the server**. To keep your data, run your own MariaDB, export the variables in
[.env.example](.env.example), and use `go run ./cmd/server`.

`make setup` also downloads the MaxMind GeoLite2 database used for country blocking.
It has its own license and isn't part of this repository.

## Development

| Command | What it does |
| --- | --- |
| `make dev` | Run the app with sample data |
| `make test` | Run all tests against a temporary MariaDB |
| `make check` | Build assets, run static analysis, and test |
| `make build` | Build `bin/joeffl` and `bin/joeffl-admin` |
| `make accessibility` | Run browser accessibility checks |
| `make security` | Check dependencies for known vulnerabilities |
| `make geoip` | Download the GeoLite2 database if it's missing |

JoeLog is a Go server with HTMX and Tailwind CSS. Data is stored in MariaDB, and
attachments in local or S3-compatible storage. The code still uses the project's
earlier name, `joeffl`, for its module and binaries.

After editing the guides in `docs/mcp-clients`, run `go generate ./internal/web` and
`make assets`.

### Admin interface

1. Sign in as `joe@example.com`, open **Account security**, and set up an authenticator.
2. Open <http://localhost:8080/admin> and sign in again. Use `localhost`, not `127.0.0.1`.

The admin interface is read-only by default. To allow changes, start it with
`ADMIN_MUTATIONS_ENABLED=true make dev`.

## Self-hosting

> [!WARNING]
> JoeLog doesn't back up or restore its database yet. Set up your own MariaDB backups,
> and test restoring one, before you store records you can't afford to lose.

Outside development, JoeLog won't start without:

- **MariaDB** over verified TLS.
- **S3-compatible storage** with a private, existing bucket that supports SSE-S3.
- **SMTP** for verification and password reset email.
- **Two different encryption keys**, `MFA_ENCRYPTION_KEY` and `FORM_4473_ENCRYPTION_KEY`.
  Create each with `openssl rand -base64 32`, and keep them safe.

Run `joeffl-admin migrate` before starting each new release. The server checks the
database version but doesn't update it in production.

New accounts start on the Starter plan, which doesn't include uploads, PDF reports, or
sharing. Turn on everything for your own account with:

```sh
joeffl-admin set-user-plan you@example.com collector_plus --confirm 'Self-hosted'
```

[DEPLOYMENT.md](DEPLOYMENT.md) has the full steps. It's written for FreeBSD on
NearlyFreeSpeech.NET, so adapt the hosting details to your setup.

## Project status

JoeLog is in beta. The main features work and are tested, but these are unfinished:

- Database backup and a tested restore process
- An independent security review and penetration test
- A full WCAG 2.2 AA accessibility audit
- Legal and compliance review of the bound-book and Form 4473 features

[PLAN.md](PLAN.md) tracks each milestone.

## Documentation

- [Architecture decisions](docs/adr)
- [MCP setup and tools](docs/headless-mcp.md), and [guides for each AI client](docs/mcp-clients/README.md)
- [Plans and limits](docs/entitlements-plan.md)
- [Deployment](DEPLOYMENT.md)

## Security

Please don't open a public issue for a vulnerability. Email
[aubergine@joelog.com](mailto:aubergine@joelog.com?subject=Security%20report) with
"Security report" in the subject, and leave out real firearm or personal records.

## License

JoeLog is source-available under the [O'Saasy License](LICENSE.md). You can use, change,
self-host, and share it, but you can't offer it to others as a competing hosted service.
It isn't an OSI-approved open-source license.

Third-party components keep their own licenses, listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
