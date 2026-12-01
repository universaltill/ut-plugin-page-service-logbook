# Review: v0.4.0, main-till receipts in the picker (ut-docs#3707) and retention purge (ut-docs#3708)

Date: 2026-12-01. Reviewer: Opus 5.5 (author Sonnet 5.5). Full record: ut-docs
`code-reviews/2026-12-01-3707-3708-receipts-sync-retention-by-country.md`.

- Picker: unwraps core's one-row `[{receipts,truncated,unavailable,reason}]`, dedup by id (own first), main-only flagged, silent on `disabled` or a missing view, notice on `unreachable`. Main stays authoritative for claims (`already_linked`); main does not re-check that the sale exists (pre-existing trust in the replica, noted).
- Purge: main only, default off, dry run counts only, once a day, 200 staff per run, archived AND both dates older than the period, period = max(current, highest seen), country read per run (unreadable = skip), audit counts only, logbook tables only. Lines of an archived member inside another member's old entry go too (same as GB hard delete); totals note on reports.
- Gate (Reviewer): gofmt, go vet (native + wasip1), `go test ./...`, validate.sh v0.4.0, guard-plugin-i18n, build.sh, realhost-test.sh against the core branch: 8/8 PASS.

## Open finding (must land before publish or enabling the purge)

R1 (medium): `RetentionYears` gives 6 for any non-empty country that is not DE/TR, so a non-ISO value ("Germany", "de-DE") gets 6 instead of the longest 10. Core's `resolveKeepYears` was fixed the same way (non-alpha-2 = longest). The plugin patch (test + guard) is in the epic notes (`notes-07-review.md`); FIXED test first (red `RetentionYears("Germany") = 6, want 10`, then green) with the same alpha-2 guard. Low likelihood (core stores a country code), but it is a legal-period floor.

Accepted: host clock trusted (a far-ahead clock would purge early; default off, dry run first); "on" can be chosen without a dry-run day.

Verdict: approve to commit; not to publish until `min_pos_version` is raised to the core release with the map and the view. `PUBLISH_ENABLED` stays unset.
