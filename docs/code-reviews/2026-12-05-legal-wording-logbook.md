# Review: legal-reviewed warning wording (ut-docs#70)

Reviewer: Fable via Skill(legal) (record: ut-docs legal-reviews, 2026-12-05); author Sonnet.
What shipped: English text only: retention warnings GB/DE/TR/unknown, export hint (real menu path,
366-day export cap noted), exported toggle, staff-list toggle, README path. No code change.
Findings applied: GB adds tax/VAT records; DE explains 6/8/10 years (s.147 AO) and that an export may
not replace the original; TR adds 10 years (TTK art. 82); menu names corrected; "risk is yours" now names the duty.
Deferred (cards): raise the TR purge period to 10 years before the TR track resumes; apply the same GB text
to the per-staff delete warning; "Export everything" button in the clear dialog.
Verification: go test, build, validate, guard-plugin-i18n, shellcheck, version-bump test pass.
Verdict: APPROVE.
Pre-flight: till help n/a; en.json updated (plugin bundle, English only); legal review done; review record this file.
