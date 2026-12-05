//go:build !wasip1

package app_test

import (
	"strings"
	"testing"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/app"
	"github.com/universaltill/ut-plugin-page-service-logbook/src/store"
)

func storeInput(name, user string) store.StaffInput {
	return store.StaffInput{Name: name, LinkedUserID: user}
}

func twoLineSale(id, created, cashier string) map[string]any {
	return map[string]any{"id": id, "receipt_no": "R" + id, "sale_type": "sale", "business_date": "2026-11-27",
		"currency": "GBP", "total_minor": 5000, "tip_minor": 0, "fiscal_signed": true, "created_at": created, "cashier_id": cashier,
		"lines": []map[string]any{
			{"line_no": 1, "item_id": "i1", "name": "Cut", "quantity": 1, "total_minor": 3000},
			{"line_no": 2, "item_id": "i2", "name": "Gel nails", "quantity": 1, "total_minor": 2000}},
		"payments": []map[string]any{{"method_id": "cash", "amount_minor": 5000}}}
}

// Categories: only "Hair" (c1) is a service: line 2 (Nails, c2) is not.
func logRig(t *testing.T) rig {
	r := newRig(t, "GB")
	if err := r.a.S.SetCategories([]string{"c1"}); err != nil {
		t.Fatal(err)
	}
	s2 := twoLineSale("s2", "2026-11-27 10:00:00", "u9")
	s2["lines"].([]map[string]any)[0]["total_minor"] = 3500
	r.f.SetView("sales.receipts.v1", []map[string]any{twoLineSale("s1", "2026-11-27 09:00:00", "u1"), s2})
	return r
}

func TestLogThisPreselectsNewestSaleWithOneStaffSelectForServiceLine(t *testing.T) {
	r := logRig(t)
	r.staff(t, "Ann")
	d := docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	s := text(d)
	if !strings.Contains(s, `"value":"s2"`) || !strings.Contains(s, "last_save") || !strings.Contains(s, `"name":"line_1"`) || strings.Contains(s, `"name":"line_2"`) {
		t.Fatalf("newest sale, one select for the service line only: %s", s)
	}
	if !strings.Contains(s, "service_logbook.last.nobody") {
		t.Fatalf("Nobody option: %s", s)
	}
}

func TestLogThisManagerSeesAllRecentSalesCashierOnlyOwn(t *testing.T) {
	r := logRig(t)
	r.staff(t, "Ann")
	d := docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	if s := text(d); !strings.Contains(s, `"value":"s1"`) || !strings.Contains(s, `"value":"s2"`) {
		t.Fatalf("manager (reports) is offered both sales: %s", s)
	}
}

func TestLogThisIsCompactNoTableForLinesAndSaveFollowsTheLines(t *testing.T) {
	r := logRig(t)
	r.staff(t, "Ann")
	s := text(docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))) // two sales: the pick form exists
	head := s[:strings.Index(s, "last_save")]
	if strings.Contains(head, `"type":"table"`) || strings.Contains(head, "assign_help") {
		t.Fatalf("lines are form rows, not a table, no help paragraph: %s", s)
	}
	if strings.Contains(s, "last_pick") && strings.Index(s, "last_pick") < strings.Index(s, "last_save") {
		t.Fatalf("Save comes before the pick-another-sale form: %s", s)
	}
	if !strings.Contains(s, `"literal":"Cut`) {
		t.Fatalf("each staff select is labelled with its line name: %s", s)
	}
}

func TestLogThisSaveStoresOneEntryAndNeverTouchesSales(t *testing.T) {
	r := logRig(t)
	st := r.staff(t, "Ann")
	d := docOf(t)(r.a.Action(ask(app.ViewLast, "last_save", mgr, map[string]any{"sale": "s2", "line_1": st.ID, "line_2": st.ID})))
	if !strings.Contains(text(d), "last.saved") {
		t.Fatalf("%s", text(d))
	}
	day, _ := r.a.S.DayList("2026-11-27")
	if len(day) != 1 || day[0].SaleRef != "s2" || day[0].TotalMinor != 3500 || day[0].Mode != "linked" {
		t.Fatalf("%+v", day)
	}
	// logging the same sale again: the sale is gone from the list
	d = docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	if s := text(d); strings.Contains(s, `"value":"s2"`) {
		t.Fatalf("s2 is logged already: %s", s)
	}
	// a forged second save is refused, nothing more written
	r.a.Action(ask(app.ViewLast, "last_save", mgr, map[string]any{"sale": "s2", "line_1": st.ID}))
	if n := r.a.S.CountEntries(); n != 1 {
		t.Fatalf("entries = %d", n)
	}
}

func TestLogThisCashierSeesOwnSalesOnlyAndOwnDayList(t *testing.T) {
	r := logRig(t)
	st := r.staff(t, "Ann")
	d := docOf(t)(r.a.View(ask(app.ViewLast, "", cash, nil)))
	if s := text(d); !strings.Contains(s, `"value":"s1"`) || strings.Contains(s, `"value":"s2"`) {
		t.Fatalf("cashier u1 sees only own sale s1: %s", s)
	}
	docOf(t)(r.a.Action(ask(app.ViewLast, "last_save", cash, map[string]any{"sale": "s1", "line_1": st.ID})))
	docOf(t)(r.a.Action(ask(app.ViewLast, "last_save", mgr, map[string]any{"sale": "s2", "line_1": st.ID})))
	d = docOf(t)(r.a.View(ask(app.ViewLast, "", cash, nil)))
	if s := text(d); !strings.Contains(s, `"minor":3000`) || strings.Contains(s, `"minor":3500`) {
		t.Fatalf("cashier's day list shows own entries only: %s", s)
	}
	d = docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	if s := text(d); !strings.Contains(s, `"minor":3000`) || !strings.Contains(s, `"minor":3500`) {
		t.Fatalf("manager sees all: %s", s)
	}
}

func TestLogThisEmptyStatesNeverErrors(t *testing.T) {
	r := newRig(t, "GB") // no sales, no staff
	d := docOf(t)(r.a.View(ask(app.ViewLast, "", cash, nil)))
	if !strings.Contains(text(d), "log.nostaff.cashier") {
		t.Fatalf("cashier with no staff: %s", text(d))
	}
	d = docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	if !strings.Contains(text(d), "log.nostaff.title") {
		t.Fatalf("manager with no staff: %s", text(d))
	}
	r.staff(t, "Ann")
	d = docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	if !strings.Contains(text(d), "last.empty.title") || !strings.Contains(text(d), "other_entry") {
		t.Fatalf("no sale: empty state and the way to the other entry: %s", text(d))
	}
}

func TestLogThisOtherEntryAndFreeFormActionsRouteThrough(t *testing.T) {
	r := logRig(t)
	st := r.staff(t, "Ann")
	d := docOf(t)(r.a.Action(ask(app.ViewLast, "other_entry", mgr, nil)))
	if !strings.Contains(text(d), "log_save") {
		t.Fatalf("free form: %s", text(d))
	}
	docOf(t)(r.a.Action(ask(app.ViewLast, "log_save", mgr, map[string]any{"staff": st.ID, "payment": "cash", "item_0": "i1"})))
	if r.a.S.CountEntries() != 1 {
		t.Fatal("the other-entry form posts back to this view and is handled")
	}
}

func TestLogThisDefaultsToLinkedStaffOrOnlyStaff(t *testing.T) {
	r := logRig(t)
	ann := r.staff(t, "Ann")
	d := docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil)))
	if !strings.Contains(text(d), `"name":"line_1"`) || !strings.Contains(text(d), `"value":"`+ann.ID+`"`) {
		t.Fatalf("a single staff member is preselected: %s", text(d))
	}
	bob := r.staff(t, "Bob")
	_, _ = r.a.S.EditStaff(bob.ID, storeInput("Bob", "u1"))
	d = docOf(t)(r.a.View(ask(app.ViewLast, "", cash, nil)))
	if !strings.Contains(text(d), `"value":"`+bob.ID+`"`) {
		t.Fatalf("staff linked to the operator is preselected: %s", text(d))
	}
}

func tipSale() map[string]any {
	s := twoLineSale("s3", "2026-11-27 11:00:00", "u9")
	s["tip_minor"] = 500
	s["lines"] = []map[string]any{
		{"line_no": 1, "item_id": "i1", "name": "Cut", "quantity": 1, "total_minor": 3000},
		{"line_no": 2, "item_id": "", "name": "Loyalty discount", "quantity": 1, "total_minor": -200}}
	return s
}

func TestLogThisTipDefaultsToWhoeverDidTheFirstLineNotTheFirstStaff(t *testing.T) {
	r := newRig(t, "GB")
	r.f.SetView("sales.receipts.v1", []map[string]any{tipSale()})
	a := r.staff(t, "Ann")
	b := r.staff(t, "Bea")
	d := text(docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil))))
	i := strings.Index(d, `"name":"tip_to"`)
	if i < 0 || !strings.Contains(d[i:], `"value":""`) || !strings.Contains(d[i:], "service_logbook.last.tip_first_line") || strings.Contains(d[i:], "service_logbook.last.nobody") {
		t.Fatalf("tip_to offers the empty 'whoever did the first line' option, selected: %s", d)
	}
	if strings.Contains(d, `"name":"line_2"`) {
		t.Fatalf("an itemless negative (discount) line gets no staff picker: %s", d)
	}
	_ = a
	docOf(t)(r.a.Action(ask(app.ViewLast, "last_save", mgr, map[string]any{"sale": "s3", "line_1": b.ID, "tip_to": ""})))
	day, _ := r.a.S.DayList("2026-11-27")
	if len(day) != 1 || day[0].StaffID != b.ID || day[0].TipMinor != 500 {
		t.Fatalf("tip goes to B on one entry, none for A: %+v", day)
	}
}

func TestLogThisNegativeLineWithItemGetsNoPickerAndSaveWorks(t *testing.T) {
	r := newRig(t, "GB")
	s := tipSale()
	s["lines"] = []map[string]any{
		{"line_no": 1, "item_id": "i1", "name": "Cut", "quantity": 1, "total_minor": 3000},
		{"line_no": 2, "item_id": "i2", "name": "Refund", "quantity": 1, "total_minor": -200}}
	r.f.SetView("sales.receipts.v1", []map[string]any{s})
	a := r.staff(t, "Ann")
	d := text(docOf(t)(r.a.View(ask(app.ViewLast, "", mgr, nil))))
	if strings.Contains(d, `"name":"line_2"`) || !strings.Contains(d, `"name":"line_1"`) {
		t.Fatalf("a negative line with an item id gets no staff picker: %s", d)
	}
	docOf(t)(r.a.Action(ask(app.ViewLast, "last_save", mgr, map[string]any{"sale": "s3", "line_1": a.ID, "line_2": a.ID})))
	day, _ := r.a.S.DayList("2026-11-27")
	if len(day) != 1 || day[0].TotalMinor != 3000 {
		t.Fatalf("only the positive service is logged: %+v", day)
	}
}
