# Service Staff Logbook (`ut-plugin-page-service-logbook`)

A Universal Till plugin for service shops (hairdressers, nail bars, barbers):
a logbook of **who did which service, the tips they got, and what they took in
cash and card**. Staff do not need a till login. ADR-0149, epic
universaltill/ut-docs#3691.

> **Status: wired to the real till host (ABI 2), not published.** The
> plugin uses the plugin-SQLite host functions (`db_exec` / `db_query`,
> permission `db:own`, migrations in `db/migrations`, universal-till #2794)
> and the plugin-records channel (`records_forward`, snapshots, universal-till
> #2783) through the official Go guest SDK (`src/host/wasm.go`). A real-host
> test runs the built `plugin.wasm` in a universal-till checkout:
> `scripts/realhost-test.sh <universal-till checkout>`.
> `shop.context.v2` country and `business_date` (ut-docs#7231) and the tips
> seam (#7108: permission `payout:suggest`, hook `tips.suggest.ask`) are on
> till main and wired here.
> `min_pos_version` is `0.37.1`, the first till release holding all of that.
> **Uninstalling removes the logbook's data** (ADR-0247): the manifest has no
> `retention` block, so core keeps a removed plugin's data only for its
> 30-day recovery window, and "delete its saved data now" can run at once.
> Export first (Settings > Data management > Export / report).
>
> **Not published.** The release workflows are gated on the repo variable
> `PUBLISH_ENABLED == 'true'` (unset by default): a merge cuts no tag and
> uploads nothing until the owner turns it on.
>
> **Nothing is installed or enabled by default.** A shop installs it on an
> explicit click; without the install there are no hooks, no tables and no
> records sent.

## What it does

| Card (universaltill/ut-docs) | Part |
|---|---|
| #3700 | repo, manifest, schema, staff admin page, country-dependent delete |
| #3701 | entry popup on the sell screen (free money entry) |
| #3702 | linked money entry: pick a till sale (forced in DE and TR) |
| #3703 | replica tills forward entries to the main till |
| #3704 | per-staff reports panel and CSV exports |
| #3705 | month/year comparisons and logbook-vs-till reconciliation |
| #7108 | tips pre-fill: the plugin half (`tips.suggest.ask`, permission `payout:suggest`) |

* **Delete rule (ADR-0149 §4).** Country `GB`: the person and all their entries
  are erased after a typed-name confirmation. Any other or unknown country:
  the person is archived and shown as "Former staff #N", amounts stay. The
  country comes from `shop.context.v2.country` (core card pending) and fails
  closed to *archive*.
* **Money.** Integer minor units plus an ISO currency everywhere; totals never
  mix currencies. The tip is its own column, not part of the service total.
* **No write path to core.** The plugin holds no write or egress permission
  (`scripts/validate.sh` enforces the exact permission set) and never writes
  till sales or `worker_allocations`.
* **Offline-first.** Every action touches only local SQLite and the local
  records outbox; nothing waits on the network.
* **CSV is not a link on a page.** The view vocabulary has no download
  component. Totals and entries are exported through **Settings > Data >
  Export** (`export` entries, manager-gated by core).

## Log this and Clear the logbook (0.5.0)

* **Log this** is the button in the sell screen's "Plugin actions" strip. It
  opens `logbook.last`: the newest of today's sales (the signed-in cashier's
  own when sign-in is on; up to 5 listed) is preselected, each service line
  (an item of the chosen service categories; none chosen = every line) gets a
  staff select with "Nobody" last, Save writes one entry per staff member
  linked to the sale (`sale_ref`), in free and linked mode. Nothing is written
  to core sales. "Other entry" opens the free or linked form. A cashier sees
  and changes only their own entries; reports, admin and clear are manager-only.
* **Clear the logbook** (Admin, last section, manager, main till only): two
  steps. Step 1 lists what goes (entries and lines; optionally the staff list),
  what stays (till sales, payments, receipts, tip payouts) and the retention
  warning for the shop country (GB, DE, TR; unknown = all three) with the
  export hint. Step 2 needs the shop name typed (or the word CLEAR when the shop
  has no name) and "I have exported". Each clear writes one row to
  `logbook_clears` (when, who, counts) and bumps `clear_seq`; replicas follow the
  counter in the config snapshot and drop their local copies, and the main
  refuses (`cleared`) a forwarded entry stamped with an older counter.

## Layout

```
manifest.json            ABI 2 page plugin, db.migrations, records_forward
db/migrations/           0001_init.sql, 0002_line_claims.sql, 0003_retention_audit.sql, 0004_clears.sql (one statement per db_exec)
locales/en.json          English only; de/tr arrive from Weblate (ADR-0160)
src/host/                ports: DB, Views, Records, Clock, IDs (+ wasm.go binding)
src/hosttest/            in-memory host for native tests (real SQLite via modernc)
src/store/               staff, entries, linked, apply-on-main, reports, tips
src/export/              CSV
src/views/  src/app/     view documents, ui.view/ui.action routing, handlers
```

## Develop

```
go vet ./... && GOOS=wasip1 GOARCH=wasm go vet ./...
gofmt -l .            # no output
go test ./...         # native, no till needed
scripts/build.sh && scripts/validate.sh && scripts/guard-plugin-i18n.sh
shellcheck scripts/*.sh && scripts/check-version-bump.test.sh
```

See `CLAUDE.md` for the rules of this repo. Legal-sensitive texts (the GB delete
warning, the archive notice) must pass legal review before the plugin is
published.

## License

MIT, see `LICENSE`.
