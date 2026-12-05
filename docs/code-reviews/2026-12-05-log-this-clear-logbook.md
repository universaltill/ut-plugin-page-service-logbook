# Review: v0.5.0 "Log this", Clear the logbook, uninstall deletes data (ut-docs#70, ADR-0247)

Reviewer: Fable (author Sonnet). Tester: separate agent, real driven run on a sideloaded till.

What shipped: "Log this" view (logbook.last) from the sell-screen Plugin actions button: recent sale
preselected, staff select per service line, one linked entry per staff in the plugin's own tables,
core sales untouched (row-diff test and realhost test). Cashier day list limited to own entries.
"Clear the logbook" (manager, main till, exact typed shop name or CLEAR + exported toggle, retention
warnings GB tips 3y / pay 6y, DE 10y, TR 5y), migration 0004, clear_seq on snapshot/wire.
Manifest 0.5.0, min_pos_version 0.37.1, no retention block.

Findings: L1 tip_to defaulted to first staff (fixed, test); L2 clear_seq bumped after deletes
(fixed: audit+bump first, residual window commented); L3 wrong ADR number (fixed); L4 last_save does
not check the cashier rang the sale (accepted, same as existing linked form, follow-up card);
L5 replica offline during a clear loses later entries (accepted, in ADR-0247); L6 nits fixed.
Tester: case-insensitive confirm (fixed to exact); destructive buttons stay primary style
(needs a core form submit_style, card); overlay clipping (core css fix, separate PR; view made compact).

Verification: gofmt, vet (native + wasip1), go test, build, validate, guard-plugin-i18n, shellcheck,
check-version-bump, realhost-test.sh against a core checkout; reverts in a copy fail their tests.
Not verified: real touch hardware, German/Persian wrap, cashier session in UI, second till.
Verdict: APPROVE. Deferred: legal review of warning text before publish; publish variables.
Pre-flight: plan/price n/a; capability claim n/a (README updated); till help n/a; en.json updated; ADR-0247; manifest no new field; review record this file.
