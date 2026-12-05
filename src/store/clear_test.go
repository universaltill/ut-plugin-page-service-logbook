//go:build !wasip1

package store_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/store"
)

func shopWithName(e env, name string) {
	e.f.SetView("shop.context.v2", []map[string]any{{"store_name": name, "currency_code": "GBP", "currency_decimals": 2, "locale": "en",
		"country": "GB", "business_date": "2026-11-27"}})
}

func seedEntries(t *testing.T, e env) store.Staff {
	t.Helper()
	st := mustStaff(t, e, "Ann")
	for i := 0; i < 2; i++ {
		if _, err := e.s.CreateFree(boss, free(st.ID, 1000, 50)); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func TestClearNeedsExportedAndTypedName(t *testing.T) {
	e := newEnv(t, "GB")
	shopWithName(e, "Shear Joy")
	seedEntries(t, e)
	for _, in := range []store.ClearInput{
		{Typed: "Shear Joy", Exported: false},
		{Typed: "shear", Exported: true},
		{Typed: "shear joy", Exported: true},
		{Typed: "", Exported: true},
	} {
		if _, err := e.s.Clear(boss, in, "CLEAR"); !errors.Is(err, store.ErrNotConfirmed) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	if e.s.CountEntries() != 2 || e.s.CountLines() != 2 || e.s.ClearSeq() != 0 {
		t.Fatal("nothing deleted without both confirmations")
	}
}

func TestClearDeletesEntriesKeepsStaffAuditsAndBumpsSeq(t *testing.T) {
	e := newEnv(t, "GB")
	shopWithName(e, "Shear Joy")
	seedEntries(t, e)
	res, err := e.s.Clear(boss, store.ClearInput{Typed: " Shear Joy ", Exported: true}, "CLEAR")
	if err != nil || res.Entries != 2 || res.Lines != 2 || res.Staff != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if e.s.CountEntries() != 0 || e.s.CountLines() != 0 || e.s.ClearSeq() != 1 {
		t.Fatalf("entries %d lines %d seq %d", e.s.CountEntries(), e.s.CountLines(), e.s.ClearSeq())
	}
	if l, _ := e.s.ListStaff(true); len(l) != 1 {
		t.Fatal("staff list kept unless asked")
	}
	rows, _ := e.f.DB().Query("SELECT by_user_id, entries_n, lines_n, staff_n FROM logbook_clears")
	if len(rows) != 1 || rows[0]["by_user_id"] != "u9" || rows[0]["entries_n"] != int64(2) || rows[0]["lines_n"] != int64(2) || rows[0]["staff_n"] != int64(0) {
		t.Fatalf("audit row: %v", rows)
	}
	var snap store.SnapConfig
	if ok, _ := e.f.Records().SnapshotGet("config", &snap); !ok || snap.ClearSeq != 1 {
		t.Fatalf("snapshot carries clear_seq: %+v", snap)
	}
}

func TestClearWithStaffAndFallbackWord(t *testing.T) {
	e := newEnv(t, "GB") // no store_name in the view: the confirm word is expected
	seedEntries(t, e)
	if _, err := e.s.Clear(boss, store.ClearInput{Typed: "Shear Joy", Exported: true, WithStaff: true}, "CLEAR"); !errors.Is(err, store.ErrNotConfirmed) {
		t.Fatalf("the word, not a name: %v", err)
	}
	if _, err := e.s.Clear(boss, store.ClearInput{Typed: "clear", Exported: true, WithStaff: true}, "CLEAR"); !errors.Is(err, store.ErrNotConfirmed) {
		t.Fatalf("the word is case-sensitive: %v", err)
	}
	res, err := e.s.Clear(boss, store.ClearInput{Typed: " CLEAR ", Exported: true, WithStaff: true}, "CLEAR")
	if err != nil || res.Staff != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if l, _ := e.s.ListStaff(true); len(l) != 0 {
		t.Fatal("staff list deleted on request")
	}
}

func TestClearManagerOnlyMainOnlyAndTouchesNothingElse(t *testing.T) {
	e := newEnv(t, "GB")
	shopWithName(e, "S")
	seedEntries(t, e)
	in := store.ClearInput{Typed: "S", Exported: true}
	if _, err := e.s.Clear(store.Actor{UserID: "u1"}, in, "CLEAR"); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("cashier: %v", err)
	}
	e.f.Role = "replica"
	e.s.BeginEvent()
	if _, err := e.s.Clear(boss, in, "CLEAR"); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("replica: %v", err)
	}
	e.f.Role = "main"
	e.s.BeginEvent()
	if _, err := e.s.Clear(store.Actor{NoSignIn: true}, in, "CLEAR"); err != nil {
		t.Fatalf("no sign-in = no role limits: %v", err)
	}
	for _, q := range e.f.WriteStmts {
		if len(q) > 11 && (q[:11] == "DELETE FROM" && !contains(q, "entry_lines") && !contains(q, "entries") && !contains(q, "staff")) {
			t.Fatalf("unexpected delete: %s", q)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestApplyRejectsEntryStampedWithOlderClearSeq(t *testing.T) {
	e := newEnv(t, "GB")
	shopWithName(e, "S")
	st := seedEntries(t, e)
	if _, err := e.s.Clear(boss, store.ClearInput{Typed: "S", Exported: true}, "CLEAR"); err != nil {
		t.Fatal(err)
	}
	w := wireFor(st.ID, "late1")
	if ae := e.s.Apply("t2", w); ae == nil || ae.Retry || ae.Reason != "cleared" {
		t.Fatalf("no seq (= 0) after a clear: %+v", ae)
	}
	w.ClearSeq = 1
	w.Entry.ID = "late2"
	if ae := e.s.Apply("t2", w); ae != nil {
		t.Fatalf("current seq is accepted: %+v", ae)
	}
}

func wireFor(staff, id string) store.Wire {
	return store.Wire{Entry: store.WireEntry{ID: id, Author: "u1", StaffID: staff, BusinessDate: "2026-11-27", Currency: "GBP",
		Payment: "cash", TotalMinor: 100, Mode: "free", CreatedAt: "2026-11-27T09:00:00Z"},
		Lines: []store.WireLine{{LineNo: 1, Name: "Cut", Qty: 1, AmountMinor: 100, StaffID: staff}}}
}

func TestReplicaPurgesOnHigherSeqAndStampsForwards(t *testing.T) {
	e := newEnv(t, "GB")
	e.f.Role = "replica"
	e.f.Snaps["staff"] = json.RawMessage(`{"staff":[{"id":"s1","display_name":"Ann"}]}`)
	e.f.Snaps["config"] = json.RawMessage(`{"money_entry":"free","service_categories":[],"clear_seq":0}`)
	e.s.BeginEvent()
	if _, err := e.s.CreateFree(boss, free("s1", 1000, 0)); err != nil {
		t.Fatal(err)
	}
	if e.s.CountEntries() != 1 || len(e.f.Out) != 1 {
		t.Fatal("queued locally")
	}
	var w store.Wire
	_ = json.Unmarshal(e.f.Out[0].Payload, &w)
	if w.ClearSeq != 0 {
		t.Fatalf("stamped with the seq the replica knows: %d", w.ClearSeq)
	}
	if e.s.SyncClear() {
		t.Fatal("same seq: nothing to purge")
	}
	e.f.Snaps["config"] = json.RawMessage(`{"money_entry":"free","service_categories":[],"clear_seq":2}`)
	e.s.BeginEvent()
	if !e.s.SyncClear() {
		t.Fatal("higher seq purges")
	}
	if e.s.CountEntries() != 0 || e.s.CountLines() != 0 || e.s.ClearSeq() != 2 {
		t.Fatalf("entries %d lines %d seq %d", e.s.CountEntries(), e.s.CountLines(), e.s.ClearSeq())
	}
	e.s.BeginEvent()
	if _, err := e.s.CreateFree(boss, free("s1", 1000, 0)); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(e.f.Out[len(e.f.Out)-1].Payload, &w)
	if w.ClearSeq != 2 {
		t.Fatalf("new entries carry seq 2: %d", w.ClearSeq)
	}
}

func TestClearWritesAuditAndSeqBeforeAnyDelete(t *testing.T) {
	e := newEnv(t, "GB")
	shopWithName(e, "S")
	seedEntries(t, e)
	e.f.WriteStmts = nil
	if _, err := e.s.Clear(boss, store.ClearInput{Typed: "S", Exported: true}, "CLEAR"); err != nil {
		t.Fatal(err)
	}
	audit, del := -1, -1
	for i, q := range e.f.WriteStmts {
		if audit < 0 && contains(q, "logbook_clears") {
			audit = i
		}
		if del < 0 && contains(q, "DELETE FROM") {
			del = i
		}
	}
	if audit < 0 || del < 0 || audit > del {
		t.Fatalf("audit row (%d) must precede the first delete (%d): %v", audit, del, e.f.WriteStmts)
	}
}

func TestClearRefusesWhenACountFailsNothingAudited(t *testing.T) {
	e := newEnv(t, "GB")
	shopWithName(e, "Shear Joy")
	seedEntries(t, e)
	e.f.FailQuery = "FROM entry_lines"
	_, err := e.s.Clear(boss, store.ClearInput{Typed: "Shear Joy", Exported: true}, "CLEAR")
	e.f.FailQuery = ""
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a failed count is refused, never audited as -1: %v", err)
	}
	if e.s.CountEntries() != 2 || e.s.ClearSeq() != 0 {
		t.Fatalf("nothing deleted or counted: %d %d", e.s.CountEntries(), e.s.ClearSeq())
	}
}
