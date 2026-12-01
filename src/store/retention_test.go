//go:build !wasip1

package store_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/store"
)

// age is the fake clock minus y years m months (the clock is 2026-11-27).
func age(e env, y, m int) time.Time { return e.f.Time.AddDate(-y, -m, 0) }

// archived inserts an archived member whose archive date and last entry
// date are given (one entry with one line on lastEntry).
func archived(t *testing.T, e env, id string, archivedAt, lastEntry time.Time) {
	t.Helper()
	db := e.f.DB()
	n := e.s.CountEntries()
	if _, err := db.Exec(`INSERT INTO staff (id, display_name, status, pseudo_no, created_at, archived_at) VALUES (?, '', 'archived', ?, '2000-01-01T00:00:00Z', ?)`,
		id, n+1, archivedAt.UTC().Format("2006-01-02T15:04:05Z")); err != nil {
		t.Fatal(err)
	}
	entry(t, e, id+"-e", id, lastEntry)
}

func entry(t *testing.T, e env, id, staff string, day time.Time) {
	t.Helper()
	db := e.f.DB()
	if _, err := db.Exec(`INSERT INTO entry_lines (entry_id, line_no, name, qty, amount_minor, staff_id) VALUES (?, 1, 'Cut', 1, 3000, ?)`, id, staff); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO entries (id, origin_till_id, author_user_id, staff_id, business_date, currency, payment_type, total_minor, created_at)
		VALUES (?, 'local', 'u1', ?, ?, 'EUR', 'cash', 3000, '2000-01-01T00:00:00Z')`, id, staff, day.Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
}

func staffIDs(t *testing.T, e env) string {
	t.Helper()
	rows, _ := e.f.DB().Query("SELECT id FROM staff ORDER BY id")
	var out []string
	for _, r := range rows {
		out = append(out, r["id"].(string))
	}
	return strings.Join(out, ",")
}

func purgeOn(t *testing.T, e env) {
	t.Helper()
	if err := e.s.SetRetentionPurgeMode("on"); err != nil {
		t.Fatal(err)
	}
}

// The period runs from the END of the year of the record (DE par. 147(4) AO,
// TR VUK 253, UK HMRC): a record of year Y goes only after 31 Dec of Y+years.
func TestPurgeCountsFromYearEnd(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	cases := []struct {
		name, country, now string
		rec                string // archive date and last entry date
		last               string // last entry date; "" = same as rec
		years              int
		purged             bool
	}{
		{"DE 2016-03-15 on 2026-04-01", "DE", "2026-04-01", "2016-03-15", "", 10, false},
		{"DE 2016-03-15 on 2026-12-31", "DE", "2026-12-31", "2016-03-15", "", 10, false},
		{"DE 2016-03-15 on 2027-01-01", "DE", "2027-01-01", "2016-03-15", "", 10, true},
		{"DE 2016-12-31 on 2026-12-31", "DE", "2026-12-31", "2016-12-31", "", 10, false},
		{"DE 2016-01-01 on 2026-12-31", "DE", "2026-12-31", "2016-01-01", "", 10, false},
		{"DE 2016-12-31 on 2027-01-01", "DE", "2027-01-01", "2016-12-31", "", 10, true},
		{"TR 2020-06-01 on 2025-12-31", "TR", "2025-12-31", "2020-06-01", "", 5, false},
		{"TR 2020-06-01 on 2026-01-01", "TR", "2026-01-01", "2020-06-01", "", 5, true},
		{"GB 2019-06-01 on 2026-12-31", "GB", "2026-12-31", "2019-06-01", "", 7, false},
		{"GB 2019-06-01 on 2027-01-01", "GB", "2027-01-01", "2019-06-01", "", 7, true},
		{"GB 2019-06-01 on 2026-01-01 (6y + a March year-end is still held)", "GB", "2026-01-01", "2019-06-01", "", 7, false},
		{"FR unknown rule = 10: 2019-06-01 on 2026-01-01", "FR", "2026-01-01", "2019-06-01", "", 10, false},
		{"FR 2016-06-01 on 2027-01-01", "FR", "2027-01-01", "2016-06-01", "", 10, true},
		{"unknown 2016-06-01 on 2026-12-31", "", "2026-12-31", "2016-06-01", "", 10, false},
		// archive date and last entry date differ: each cut alone must decide
		{"DE archived 2016-03-15, last entry 2015-05-01, on 2026-04-01 (archive cut holds)", "DE", "2026-04-01", "2016-03-15", "2015-05-01", 10, false},
		{"DE archived 2015-05-01, last entry 2016-03-15, on 2026-04-01 (entry cut holds)", "DE", "2026-04-01", "2015-05-01", "2016-03-15", 10, false},
		{"DE archived 2016-03-15, last entry 2015-05-01, on 2027-01-01", "DE", "2027-01-01", "2016-03-15", "2015-05-01", 10, true},
		{"DE archived 2015-05-01, last entry 2016-03-15, on 2027-01-01", "DE", "2027-01-01", "2015-05-01", "2016-03-15", 10, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, c.country)
			e.f.Time = day(c.now).Add(9 * time.Hour)
			last := c.last
			if last == "" {
				last = c.rec
			}
			archived(t, e, "rec", day(c.rec), day(last))
			purgeOn(t, e)
			res, err := e.s.PurgeRetention()
			if err != nil || !res.Ran || res.Years != c.years {
				t.Fatalf("%+v %v, want years %d", res, err, c.years)
			}
			got := staffIDs(t, e) == ""
			if got != c.purged || (c.purged && (res.Staff != 1 || res.Entries != 1 || res.Lines != 1)) {
				t.Fatalf("purged = %v (staff left %q, %+v), want %v", got, staffIDs(t, e), res, c.purged)
			}
		})
	}
}

func TestPurgeUsesLaterOfArchiveAndLastEntryDate(t *testing.T) {
	e := newEnv(t, "DE")
	archived(t, e, "recent-entry", age(e, 12, 0), age(e, 9, 11)) // archived long ago, last entry 9y11m ago
	archived(t, e, "recent-archive", age(e, 9, 11), age(e, 12, 0))
	purgeOn(t, e)
	if res, _ := e.s.PurgeRetention(); res.Staff != 0 {
		t.Fatalf("both are inside 10 years by one of the two dates: %+v", res)
	}
	if got := staffIDs(t, e); got != "recent-archive,recent-entry" {
		t.Fatalf("staff = %q", got)
	}
}

func TestPurgeNeverTouchesActiveOrOtherStaff(t *testing.T) {
	e := newEnv(t, "DE")
	a := mustStaff(t, e, "Ann")
	entry(t, e, "old-active", a.ID, age(e, 11, 0))
	archived(t, e, "gone", age(e, 11, 0), age(e, 11, 0))
	e.f.WriteStmts = nil
	purgeOn(t, e)
	if _, err := e.s.PurgeRetention(); err != nil {
		t.Fatal(err)
	}
	if got := staffIDs(t, e); got != a.ID {
		t.Fatalf("staff = %q, want only the active member", got)
	}
	if e.s.CountEntries() != 1 {
		t.Fatalf("active member's old entry must stay, entries = %d", e.s.CountEntries())
	}
	for _, q := range e.f.WriteStmts {
		l := strings.ToLower(q)
		if strings.Contains(l, "sales") || strings.Contains(l, "worker_allocations") || strings.Contains(l, "receipt") {
			t.Fatalf("purge wrote outside the logbook: %s", q)
		}
	}
}

func TestPurgeOffByDefaultAndDryRun(t *testing.T) {
	e := newEnv(t, "DE")
	archived(t, e, "gone", age(e, 11, 0), age(e, 11, 0))
	if res, _ := e.s.PurgeRetention(); res.Ran || staffIDs(t, e) != "gone" {
		t.Fatalf("default off must delete nothing: %+v", res)
	}
	if mode := e.s.RetentionPurgeMode(); mode != "off" {
		t.Fatalf("default mode = %q", mode)
	}
	if rows, _ := e.f.DB().Query("SELECT * FROM retention_audit"); len(rows) != 0 {
		t.Fatalf("off writes no audit: %v", rows)
	}
	if err := e.s.SetRetentionPurgeMode("dry_run"); err != nil {
		t.Fatal(err)
	}
	res, _ := e.s.PurgeRetention()
	if !res.Ran || !res.DryRun || res.Staff != 1 || res.Entries != 1 || res.Lines != 1 {
		t.Fatalf("dry run counts: %+v", res)
	}
	if staffIDs(t, e) != "gone" || e.s.CountEntries() != 1 {
		t.Fatal("dry run deleted something")
	}
	rows, _ := e.f.DB().Query("SELECT dry_run, years, staff_n, entries_n, lines_n FROM retention_audit")
	if len(rows) != 1 || rows[0]["dry_run"].(int64) != 1 || rows[0]["staff_n"].(int64) != 1 || rows[0]["years"].(int64) != 10 {
		t.Fatalf("audit row: %v", rows)
	}
	if err := e.s.SetRetentionPurgeMode("bogus"); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

func TestPurgeOncePerDayAndResumes(t *testing.T) {
	e := newEnv(t, "DE")
	archived(t, e, "gone", age(e, 11, 0), age(e, 11, 0))
	purgeOn(t, e)
	if res, _ := e.s.PurgeRetention(); !res.Ran || res.Staff != 1 {
		t.Fatalf("first run: %+v", res)
	}
	archived(t, e, "gone2", age(e, 11, 0), age(e, 11, 0))
	if res, _ := e.s.PurgeRetention(); res.Ran {
		t.Fatalf("second run the same day must be a no-op: %+v", res)
	}
	e.f.Time = e.f.Time.Add(24 * time.Hour)
	if res, _ := e.s.PurgeRetention(); !res.Ran || res.Staff != 1 {
		t.Fatalf("next day: %+v", res)
	}
	if res, _ := e.s.PurgeRetention(); res.Ran {
		t.Fatalf("again same day: %+v", res)
	}
	e.f.Time = e.f.Time.Add(24 * time.Hour)
	res, _ := e.s.PurgeRetention()
	if res.Staff != 0 {
		t.Fatalf("nothing left, idempotent: %+v", res)
	}
	if rows, _ := e.f.DB().Query("SELECT id FROM retention_audit"); len(rows) != 3 {
		t.Fatalf("one audit row per run, got %d", len(rows))
	}
}

func TestPurgeReplicaNeverRuns(t *testing.T) {
	e := newEnv(t, "DE")
	archived(t, e, "gone", age(e, 11, 0), age(e, 11, 0))
	purgeOn(t, e)
	e.f.Role = "replica"
	e.s.BeginEvent()
	if res, _ := e.s.PurgeRetention(); res.Ran || staffIDs(t, e) != "gone" {
		t.Fatalf("replica purged: %+v", res)
	}
	if err := e.s.SetRetentionPurgeMode("on"); err != store.ErrForbidden {
		t.Fatalf("replica may not set the mode: %v", err)
	}
}

func TestPurgeBatchCap200(t *testing.T) {
	e := newEnv(t, "DE")
	for i := 0; i < 205; i++ {
		archived(t, e, fmt.Sprintf("s%03d", i), age(e, 11, 0), age(e, 11, 0))
	}
	purgeOn(t, e)
	res, _ := e.s.PurgeRetention()
	if res.Staff != 200 {
		t.Fatalf("batch = %d, want 200", res.Staff)
	}
	e.f.Time = e.f.Time.Add(24 * time.Hour)
	if res, _ := e.s.PurgeRetention(); res.Staff != 5 {
		t.Fatalf("resume = %d, want 5", res.Staff)
	}
}

func TestPurgeCountryChangeKeepsLongerPeriod(t *testing.T) {
	e := newEnv(t, "DE")
	purgeOn(t, e)
	if _, err := e.s.PurgeRetention(); err != nil { // sees DE: 10
		t.Fatal(err)
	}
	e.f.SetView("shop.context.v2", []map[string]any{{"currency_code": "GBP", "currency_decimals": 2, "locale": "en", "country": "TR", "business_date": "2026-11-28"}})
	e.f.Time = e.f.Time.Add(24 * time.Hour)
	archived(t, e, "six-years", age(e, 6, 0), age(e, 6, 0)) // gone under TR 5, kept under the 10 once seen
	res, _ := e.s.PurgeRetention()
	if res.Years != 10 || res.Staff != 0 {
		t.Fatalf("TR after DE keeps 10 years: %+v", res)
	}
}

func TestPurgeCountryUnreadableSkips(t *testing.T) {
	e := newEnv(t, "DE")
	archived(t, e, "gone", age(e, 11, 0), age(e, 11, 0))
	purgeOn(t, e)
	e.f.ViewErr["shop.context.v2"] = fmt.Errorf("busy")
	if res, _ := e.s.PurgeRetention(); res.Ran || staffIDs(t, e) != "gone" {
		t.Fatalf("no country, no purge: %+v", res)
	}
}

func TestPurgeAuditHasNoNames(t *testing.T) {
	e := newEnv(t, "DE")
	archived(t, e, "gone", age(e, 11, 0), age(e, 11, 0))
	purgeOn(t, e)
	_, _ = e.s.PurgeRetention()
	rows, _ := e.f.DB().Query("SELECT * FROM retention_audit")
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), "gone") {
		t.Fatalf("audit leaks an id: %s", b)
	}
	if len(rows[0]) != 7 {
		t.Fatalf("audit columns = %v, want counts and period only", rows[0])
	}
}

// The built-in table and the manifest map are one set of numbers.
func TestRetentionTableEqualsManifest(t *testing.T) {
	raw, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Retention struct {
			KeepYears          int            `json:"keep_years"`
			KeepYearsByCountry map[string]int `json:"keep_years_by_country"`
		} `json:"retention"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"DE": 10, "TR": 5, "GB": 7}
	if len(m.Retention.KeepYearsByCountry) != len(want) {
		t.Fatalf("manifest map = %v, want %v", m.Retention.KeepYearsByCountry, want)
	}
	for k, v := range want {
		if m.Retention.KeepYearsByCountry[k] != v {
			t.Fatalf("manifest %s = %d, want %d", k, m.Retention.KeepYearsByCountry[k], v)
		}
	}
	if _, star := m.Retention.KeepYearsByCountry["*"]; star {
		t.Fatal(`manifest must not carry a "*" default: unlisted countries keep keep_years (legal check pending)`)
	}
	if m.Retention.KeepYears != 10 {
		t.Fatalf("keep_years = %d, must stay the max (10)", m.Retention.KeepYears)
	}
	for _, c := range []string{"DE", "TR", "GB", "FR"} {
		w := want[c]
		if w == 0 {
			w = 10 // no "*" entry: unlisted countries take keep_years
		}
		if got := store.RetentionYears(c); got != w {
			t.Fatalf("RetentionYears(%s) = %d, want %d", c, got, w)
		}
	}
	if store.RetentionYears("") != 10 {
		t.Fatal("unknown country must be the longest (10)")
	}
	for _, c := range []string{"Germany", "GERMANY", "DE-DE", "49", "*"} {
		if got := store.RetentionYears(c); got != 10 {
			t.Errorf("RetentionYears(%q) = %d, want 10 (unknown = longest)", c, got)
		}
	}
}
