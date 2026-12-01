package store

import (
	"strconv"
	"time"
)

// Retention purge (ADR-0149 §4, ut-docs#3708). Archived staff and their
// entries are deleted once BOTH the archive date and the member's last entry
// date are older than the country's period, counted from the end of the year they fall in. Main till only, at most once a
// day, behind a setting that is off by default; deleting is irreversible, so
// enabling starts as a dry run that only counts.

// Retention years by country: the same numbers as manifest.json
// retention.keep_years_by_country (a test keeps them equal).
const (
	retentionDE      = 10
	retentionTR      = 5
	retentionGB      = 7  // UK periods run from the financial year-end (unknown): 6 years + up to one year offset <= 7 calendar years after the end of the record's year
	retentionUnknown = 10 // empty/unreadable country: the longest, fail closed
	purgeBatch       = 200
)

// RetentionYears is the period for a shop country. Anything that is not two
// upper-case letters ("", "Germany", "de-DE", "*") is unknown and takes the
// longest period, like core's resolveKeepYears; an unlisted country takes the same longest period.
func RetentionYears(country string) int {
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return retentionUnknown
	}
	switch country {
	case "DE":
		return retentionDE
	case "TR":
		return retentionTR
	case "GB":
		return retentionGB
	}
	// Every other country: the longest (keep_years). The shorter periods are
	// only the verified ones above; a legal check of the country years is pending.
	return retentionUnknown
}

// Meta keys of the purge.
const (
	MetaPurgeEnabled = "retention_purge_enabled" // "1" = on; default off
	MetaPurgeLive    = "retention_purge_dry_run" // "0" = really delete; default dry run
	metaPurgeDate    = "last_purge_date"
	metaSeenYears    = "country_seen_max_years"
)

// RetentionPurgeMode is "off" (default), "dry_run" or "on".
func (s *Store) RetentionPurgeMode() string {
	if s.GetMeta(MetaPurgeEnabled) != "1" {
		return "off"
	}
	if s.GetMeta(MetaPurgeLive) == "0" {
		return "on"
	}
	return "dry_run"
}

// SetRetentionPurgeMode changes the setting (main only). "dry_run" and "on"
// both enable the job; only "on" deletes.
func (s *Store) SetRetentionPurgeMode(mode string) error {
	if s.IsReplica() {
		return ErrForbidden
	}
	var en, live string
	switch mode {
	case "off":
		en, live = "0", "1"
	case "dry_run":
		en, live = "1", "1"
	case "on":
		en, live = "1", "0"
	default:
		return ErrInvalid
	}
	if err := s.SetMeta(MetaPurgeLive, live); err != nil {
		return err
	}
	return s.SetMeta(MetaPurgeEnabled, en)
}

// PurgeResult is one run's outcome (counts only, never names).
type PurgeResult struct {
	Ran                   bool
	DryRun                bool
	Years                 int
	Staff, Entries, Lines int
}

// PurgeRetention runs the daily purge. It never writes outside the logbook's
// own tables and never touches active staff. Nothing happens (Ran=false) when
// the setting is off, on a replica, already run today, or the country cannot
// be read (read fresh every run; the period is the longer of the current one
// and the longest ever seen here).
func (s *Store) PurgeRetention() (PurgeResult, error) {
	var res PurgeResult
	mode := s.RetentionPurgeMode()
	if mode == "off" || s.IsReplica() {
		return res, nil
	}
	now := s.h.Clock().Now().UTC()
	today := now.Format("2006-01-02")
	if s.GetMeta(metaPurgeDate) == today {
		return res, nil
	}
	shop, err := s.Shop()
	if err != nil {
		return res, nil
	}
	years := RetentionYears(shop.Country)
	if seen, _ := strconv.Atoi(s.GetMeta(metaSeenYears)); seen > years {
		years = seen
	}
	if err := s.SetMeta(metaSeenYears, strconv.Itoa(years)); err != nil {
		return res, err
	}
	// The period starts at the END of the year of the record (DE par. 147(4)
	// AO, TR VUK 253, UK HMRC): a record of year Y goes only after 31 Dec of
	// Y+years, so the cutoff is 1 Jan of (this year - years), 00:00 UTC (the
	// clock this job uses for "today").
	cut := time.Date(now.Year()-years, time.January, 1, 0, 0, 0, 0, time.UTC)
	rows, err := s.h.DB().Query(`SELECT s.id FROM staff s WHERE s.status = 'archived' AND s.archived_at IS NOT NULL AND s.archived_at < ?
		AND COALESCE((SELECT MAX(e.business_date) FROM entries e WHERE e.staff_id = s.id
			OR e.id IN (SELECT entry_id FROM entry_lines WHERE staff_id = s.id)), '') < ?
		ORDER BY s.archived_at, s.id LIMIT ?`, cut.Format("2006-01-02T15:04:05Z"), cut.Format("2006-01-02"), purgeBatch)
	if err != nil {
		return res, err
	}
	res = PurgeResult{Ran: true, DryRun: mode != "on", Years: years}
	db := s.h.DB()
	for _, r := range rows {
		id := str(r, "id")
		ec, err := db.Query(`SELECT count(*) AS n FROM (`+doomedEntries+`)`, id)
		if err != nil || len(ec) == 0 {
			return res, err
		}
		lc, err := db.Query(`SELECT count(*) AS n FROM entry_lines WHERE staff_id = ? OR entry_id IN (`+doomedEntries+`)`, id, id)
		if err != nil || len(lc) == 0 {
			return res, err
		}
		if !res.DryRun {
			// lines, entries, then the staff row last: each statement is
			// atomic and recomputes its set, so a crash can be repeated.
			if _, err := db.Exec(`DELETE FROM entry_lines WHERE staff_id = ? OR entry_id IN (`+doomedEntries+`)`, id, id); err != nil {
				return res, err
			}
			if _, err := db.Exec(`DELETE FROM entries WHERE id IN (`+doomedEntries+`)`, id); err != nil {
				return res, err
			}
			if _, err := db.Exec(`DELETE FROM staff WHERE id = ? AND status = 'archived'`, id); err != nil {
				return res, err
			}
		}
		res.Staff++
		res.Entries += int(num(ec[0], "n"))
		res.Lines += int(num(lc[0], "n"))
	}
	dry := 0
	if res.DryRun {
		dry = 1
	}
	if _, err := db.Exec(`INSERT INTO retention_audit (run_at, dry_run, years, staff_n, entries_n, lines_n) VALUES (?, ?, ?, ?, ?, ?)`,
		s.now(), dry, years, res.Staff, res.Entries, res.Lines); err != nil {
		return res, err
	}
	if !res.DryRun && res.Staff > 0 {
		s.PublishSnapshots()
	}
	return res, s.SetMeta(metaPurgeDate, today)
}
