//go:build !wasip1

package app_test

import (
	"strings"
	"testing"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/app"
)

func rc(id string) map[string]any {
	return map[string]any{"id": id, "receipt_no": "R" + id, "sale_type": "sale", "business_date": "2026-11-27",
		"currency": "EUR", "total_minor": 3000, "tip_minor": 0, "fiscal_signed": true,
		"lines":    []map[string]any{{"line_no": 1, "name": "Cut", "quantity": 1, "total_minor": 3000}},
		"payments": []map[string]any{{"method_id": "cash", "amount_minor": 3000}}}
}

func TestReplicaPickerListsMainReceiptsAndNotesUnreachable(t *testing.T) {
	r, _ := replicaRig(t, "DE", nil, "Ann")
	r.f.SetView("sales.receipts.v1", []map[string]any{rc("own1")})
	r.f.SetView("sales.receipts.main.v1", []map[string]any{{"receipts": []map[string]any{rc("main1")}, "truncated": false, "unavailable": false}})
	d := docOf(t)(r.a.View(ask(app.ViewEntry, "", mgr, nil)))
	if s := text(d); !strings.Contains(s, "own1") || !strings.Contains(s, "main1") || !strings.Contains(s, "(main till)") || strings.Contains(s, "main_unreachable") {
		t.Fatalf("both receipts, main-only flagged, no notice: %s", s)
	}
	r.f.SetView("sales.receipts.main.v1", []map[string]any{{"receipts": []any{}, "truncated": false, "unavailable": true, "reason": "unreachable"}})
	d = docOf(t)(r.a.View(ask(app.ViewEntry, "", mgr, nil)))
	if s := text(d); !strings.Contains(s, "own1") || strings.Contains(s, "main1") || !strings.Contains(s, "service_logbook.link.main_unreachable") {
		t.Fatalf("own only plus the unreachable notice: %s", s)
	}
}

func TestMaintenancePurgeAndSetting(t *testing.T) {
	r := newRig(t, "DE")
	// settings form: manager sets dry run then on; replicas and cashiers cannot
	docOf(t)(r.a.Action(ask(app.ViewAdmin, "settings_save", mgr, map[string]any{"retention_purge": "dry_run"})))
	if m := r.a.S.RetentionPurgeMode(); m != "dry_run" {
		t.Fatalf("mode = %q", m)
	}
	docOf(t)(r.a.Action(ask(app.ViewAdmin, "settings_save", cash, map[string]any{"retention_purge": "on"})))
	if m := r.a.S.RetentionPurgeMode(); m != "dry_run" {
		t.Fatalf("a cashier changed the mode: %q", m)
	}
	docOf(t)(r.a.Action(ask(app.ViewAdmin, "settings_save", mgr, map[string]any{"money_entry": "linked"})))
	if m := r.a.S.RetentionPurgeMode(); m != "dry_run" {
		t.Fatalf("a form without the field must leave the mode alone: %q", m)
	}
	docOf(t)(r.a.Action(ask(app.ViewAdmin, "settings_save", mgr, map[string]any{"retention_purge": "on"})))
	r.f.DB().Exec(`INSERT INTO staff (id, display_name, status, pseudo_no, created_at, archived_at) VALUES ('old', '', 'archived', 1, '2000-01-01T00:00:00Z', '2010-01-01T00:00:00Z')`)
	if _, err := r.a.Maintenance(); err != nil {
		t.Fatal(err)
	}
	if rows, _ := r.f.DB().Query("SELECT id FROM staff WHERE id = 'old'"); len(rows) != 0 {
		t.Fatal("the tick purges an archived member past 10 years")
	}
	d := docOf(t)(r.a.View(ask(app.ViewReports, "", mgr, nil)))
	if !strings.Contains(text(d), "service_logbook.reports.purge_note") {
		t.Fatalf("reports page notes that totals can drop after a purge: %s", text(d))
	}
}
