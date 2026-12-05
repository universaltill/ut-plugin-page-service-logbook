package store

import (
	"strconv"
	"strings"
)

// Clear the logbook (ADR-0247, owner 2026-12-05): the manager may delete every
// entry and line (and, on request, the staff list) of this logbook on the
// main till. Till sales, payments, receipts, tip payouts and
// worker_allocations are never touched (the plugin cannot write them). The
// shop carries the risk of retention periods; the page warns and asks for an
// export first.

// MetaClearSeq counts the clears; replicas follow it (SyncClear, Apply).
const MetaClearSeq = "clear_seq"

// ClearInput is the confirmation: the typed name (or word), the "I have
// exported" toggle, and whether the staff list goes too.
type ClearInput struct {
	Typed     string
	Exported  bool
	WithStaff bool
}

// ClearResult are the counts that were deleted.
type ClearResult struct{ Entries, Lines, Staff int }

// ClearSeq is the number of clears this logbook knows of (0 = none).
func (s *Store) ClearSeq() int {
	n, _ := strconv.Atoi(s.GetMeta(MetaClearSeq))
	return n
}

// ClearPhrase is what must be typed: the shop name, or word when the shop has
// none set.
func (s *Store) ClearPhrase(word string) string {
	if shop, err := s.Shop(); err == nil && strings.TrimSpace(shop.StoreName) != "" {
		return strings.TrimSpace(shop.StoreName)
	}
	return word
}

// Clear deletes the logbook after both confirmations. Manager (or sign-in
// off) and main till only. Order: audit row and counter, then lines,
// entries, (staff), then the snapshots. Every statement is atomic and
// recomputes its set, so a crash midway leaves a clear that can be repeated.
func (s *Store) Clear(a Actor, in ClearInput, word string) (ClearResult, error) {
	var res ClearResult
	if !(a.Manager || a.NoSignIn) || s.IsReplica() {
		return res, ErrForbidden
	}
	typed := strings.TrimSpace(in.Typed)
	if !in.Exported || typed == "" || typed != s.ClearPhrase(word) {
		return res, ErrNotConfirmed
	}
	res.Entries = s.count("SELECT count(*) AS n FROM entries")
	res.Lines = s.count("SELECT count(*) AS n FROM entry_lines")
	if in.WithStaff {
		res.Staff = s.count("SELECT count(*) AS n FROM staff")
	}
	if res.Entries < 0 || res.Lines < 0 || res.Staff < 0 {
		return ClearResult{}, ErrInvalid // never audit a -1
	}
	// Counter and audit row first: a replica apply that races the deletes is
	// already refused as stale, and a crash cannot leave an unaudited clear.
	// Residual window: an apply accepted just before the bump can still insert
	// after the deletes; the manager can repeat the clear.
	var err error
	db := s.h.DB()
	if _, err = db.Exec(`INSERT INTO logbook_clears (cleared_at, by_user_id, entries_n, lines_n, staff_n) VALUES (?, ?, ?, ?, ?)`,
		s.now(), a.UserID, res.Entries, res.Lines, res.Staff); err != nil {
		return ClearResult{}, err
	}
	if err = s.SetMeta(MetaClearSeq, strconv.Itoa(s.ClearSeq()+1)); err != nil {
		return ClearResult{}, err
	}
	if _, err = db.Exec("DELETE FROM entry_lines"); err != nil {
		return ClearResult{}, err
	}
	if _, err = db.Exec("DELETE FROM entries"); err != nil {
		return ClearResult{}, err
	}
	if in.WithStaff {
		if _, err = db.Exec("DELETE FROM staff"); err != nil {
			return ClearResult{}, err
		}
	}
	s.PublishSnapshots()
	return res, nil
}

// SyncClear (replica, maintenance tick): when the main's config snapshot
// carries a higher clear counter than this till has seen, delete every local
// entry and line and adopt the counter. Copies still in the outbox are
// refused by the main (cleared). Reports whether it purged.
func (s *Store) SyncClear() bool {
	if role, err := s.Role(); err != nil || role != "replica" {
		return false
	}
	var c SnapConfig
	if ok, err := s.h.Records().SnapshotGet("config", &c); err != nil || !ok || c.ClearSeq <= s.ClearSeq() {
		return false
	}
	db := s.h.DB()
	if _, err := db.Exec("DELETE FROM entry_lines"); err != nil {
		return false
	}
	if _, err := db.Exec("DELETE FROM entries"); err != nil {
		return false
	}
	return s.SetMeta(MetaClearSeq, strconv.Itoa(c.ClearSeq)) == nil
}
