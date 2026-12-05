//go:build !wasip1

package app_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/app"
)

func clearRig(t *testing.T, country string) rig {
	r := newRig(t, country)
	r.f.SetView("shop.context.v2", []map[string]any{{"store_name": "Shear Joy", "currency_code": "GBP", "currency_decimals": 2,
		"locale": "en", "country": country, "business_date": "2026-11-27"}})
	st := r.staff(t, "Ann")
	docOf(t)(r.a.Action(ask(app.ViewEntry, "log_save", mgr, map[string]any{"staff": st.ID, "payment": "cash", "item_0": "i1"})))
	return r
}

func TestAdminClearSectionAtBottomWithWarningsPerCountry(t *testing.T) {
	for country, want := range map[string][]string{
		"GB": {"clear.retention.gb"}, "DE": {"clear.retention.de"}, "TR": {"clear.retention.tr"},
		"FR": {"clear.retention.unknown"}, "": {"clear.retention.unknown"}} {
		r := clearRig(t, country)
		d := docOf(t)(r.a.View(ask(app.ViewAdmin, "", mgr, nil)))
		s := text(d)
		if !strings.Contains(s, "clear_start") || strings.Index(s, "clear_start") < strings.Index(s, "settings_save") {
			t.Fatalf("%s: clear comes after Settings: %s", country, s)
		}
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Fatalf("%s: want %s in %s", country, w, s)
			}
		}
		if strings.Contains(s, "clear_confirm") {
			t.Fatal("two steps: the typed form is not on the first screen")
		}
	}
}

func TestAdminClearTwoStepsTypedNameAndExportedToggle(t *testing.T) {
	r := clearRig(t, "GB")
	d := docOf(t)(r.a.Action(ask(app.ViewAdmin, "clear_start", mgr, map[string]any{"with_staff": false})))
	if s := text(d); !strings.Contains(s, "clear_confirm") || !strings.Contains(s, "Shear Joy") || !strings.Contains(s, "clear.exported") {
		t.Fatalf("step 2: %s", s)
	}
	for _, f := range []map[string]any{
		{"typed_name": "Shear Joy", "exported": false},
		{"typed_name": "Other", "exported": true},
		{"typed_name": "shear joy", "exported": true},
	} {
		d = docOf(t)(r.a.Action(ask(app.ViewAdmin, "clear_confirm", mgr, f)))
		if !strings.Contains(text(d), "clear.err.not_confirmed") || r.a.S.CountEntries() != 1 {
			t.Fatalf("%v: %s", f, text(d))
		}
	}
	d = docOf(t)(r.a.Action(ask(app.ViewAdmin, "clear_confirm", mgr, map[string]any{"typed_name": "Shear Joy", "exported": true})))
	if !strings.Contains(text(d), "clear.done") || r.a.S.CountEntries() != 0 {
		t.Fatalf("%s", text(d))
	}
	if l, _ := r.a.S.ListStaff(true); len(l) != 1 {
		t.Fatal("staff kept by default")
	}
}

func TestAdminClearWithStaffToggle(t *testing.T) {
	r := clearRig(t, "GB")
	docOf(t)(r.a.Action(ask(app.ViewAdmin, "clear_confirm", mgr, map[string]any{"typed_name": "Shear Joy", "exported": true, "with_staff": true})))
	if l, _ := r.a.S.ListStaff(true); len(l) != 0 {
		t.Fatal("staff list cleared when asked")
	}
}

func TestAdminClearCashierForbiddenAndReplicaNoForm(t *testing.T) {
	r := clearRig(t, "GB")
	r.a.Action(ask(app.ViewAdmin, "clear_confirm", cash, map[string]any{"typed_name": "Shear Joy", "exported": true}))
	if r.a.S.CountEntries() != 1 {
		t.Fatal("a cashier's forged clear does nothing")
	}
	rr, _ := replicaRig(t, "GB", nil, "Ann")
	d := docOf(t)(rr.a.View(ask(app.ViewAdmin, "", mgr, nil)))
	if s := text(d); !strings.Contains(s, "clear.replica") || strings.Contains(s, "clear_start") {
		t.Fatalf("replica: notice, no form: %s", s)
	}
	rr.a.Action(ask(app.ViewAdmin, "clear_confirm", mgr, map[string]any{"typed_name": "x", "exported": true}))
}

func TestRecordsApplyRefusesClearedAndMaintenanceSyncsReplica(t *testing.T) {
	r := clearRig(t, "GB")
	docOf(t)(r.a.Action(ask(app.ViewAdmin, "clear_confirm", mgr, map[string]any{"typed_name": "Shear Joy", "exported": true})))
	st, _ := r.a.S.ListStaff(false)
	raw := map[string]any{"collection": "entries", "from_till_id": "t2", "payload": map[string]any{
		"entry": map[string]any{"id": "e1", "author_user_id": "u1", "staff_id": st[0].ID, "business_date": "2026-11-27", "currency": "GBP",
			"payment_type": "cash", "total_minor": 100, "mode": "free", "created_at": "2026-11-27T09:00:00Z"},
		"lines": []map[string]any{{"line_no": 1, "name": "Cut", "qty": 1, "amount_minor": 100, "staff_id": st[0].ID}}}}
	out, err := r.a.RecordsApply(mustJSON(raw))
	m := out.(map[string]any)
	if err != nil || m["ok"] != false || m["retry"] != false || m["reason"] != "cleared" {
		t.Fatalf("%v %v", out, err)
	}
	// a replica that sees the higher counter drops its local rows on the tick
	rr, _ := replicaRig(t, "GB", nil, "Ann")
	docOf(t)(rr.a.Action(ask(app.ViewEntry, "log_save", cash, map[string]any{"staff": mustStaffID(rr), "payment": "cash", "item_0": "i1"})))
	if rr.a.S.CountEntries() != 1 {
		t.Fatal("setup")
	}
	rr.f.Snaps["config"] = []byte(`{"money_entry":"free","service_categories":[],"clear_seq":1}`)
	if _, err := rr.a.Maintenance(); err != nil || rr.a.S.CountEntries() != 0 {
		t.Fatalf("maintenance purges the replica: %d %v", rr.a.S.CountEntries(), err)
	}
}

func mustJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func mustStaffID(r rig) string {
	st, _, _ := r.a.S.Picker()
	return st[0].ID
}
