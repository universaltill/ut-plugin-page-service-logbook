//go:build !wasip1

package store_test

import (
	"errors"
	"testing"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/store"
)

// sale builds a receipt with a service line (item s1, category svc) and a
// product line (item p1, category prod).
func sale(id, created, cashier string, tip int64) map[string]any {
	r := receipt(id, true, tip, cashPay(5000))
	r["created_at"] = created
	r["cashier_id"] = cashier
	r["lines"] = []map[string]any{
		{"line_no": 1, "item_id": "s1", "name": "Cut", "quantity": 1, "total_minor": 3000},
		{"line_no": 2, "item_id": "p1", "name": "Shampoo", "quantity": 1, "total_minor": 2000}}
	return r
}

func catalogFor(e env) {
	e.f.SetView("catalog.items.v1", []map[string]any{
		{"id": "s1", "name": "Cut", "category_id": "svc", "category": "Services", "active": true},
		{"id": "p1", "name": "Shampoo", "category_id": "prod", "category": "Products", "active": true}})
}

func TestRecentSalesNewestFirstOperatorFilterAndServiceLinesOnly(t *testing.T) {
	e := newEnv(t, "GB")
	catalogFor(e)
	_ = e.s.SetCategories([]string{"svc"})
	e.f.SetView("sales.receipts.v1", []map[string]any{
		sale("a", "2026-11-27 09:00:00", "u1", 0), sale("b", "2026-11-27 10:00:00", "u2", 0), sale("c", "2026-11-27 11:00:00", "u1", 0)})
	got, err := e.s.RecentSales("", 5)
	if err != nil || len(got) != 3 || got[0].ID != "c" || got[2].ID != "a" {
		t.Fatalf("newest first: %+v %v", got, err)
	}
	if len(got[0].Lines) != 1 || got[0].Lines[0].ItemID != "s1" {
		t.Fatalf("only the service line is offered: %+v", got[0].Lines)
	}
	got, _ = e.s.RecentSales("u1", 5)
	if len(got) != 2 || got[0].ID != "c" || got[1].ID != "a" {
		t.Fatalf("operator filter: %+v", got)
	}
	got, _ = e.s.RecentSales("", 2)
	if len(got) != 2 {
		t.Fatalf("limit: %d", len(got))
	}
}

func TestRecentSalesHidesSaleWhoseServiceLinesAreLogged(t *testing.T) {
	e := newEnv(t, "GB")
	catalogFor(e)
	_ = e.s.SetCategories([]string{"svc"})
	e.f.SetView("sales.receipts.v1", []map[string]any{sale("a", "2026-11-27 09:00:00", "u1", 0)})
	st := mustStaff(t, e, "Ann")
	if _, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{1: st.ID}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.RecentSales("", 5); len(got) != 0 {
		t.Fatalf("the product line never needs logging: %+v", got)
	}
}

func TestCreateLinkedPartialAssignFreeModeLeavesSalesAlone(t *testing.T) {
	e := newEnv(t, "GB") // free mode (the default): a sale link is still allowed
	catalogFor(e)
	_ = e.s.SetCategories([]string{"svc"})
	e.f.SetView("sales.receipts.v1", []map[string]any{sale("a", "2026-11-27 09:00:00", "u1", 0)})
	st := mustStaff(t, e, "Ann")
	// line 2 is a product (skipped even when assigned); a "" assignment is Nobody
	ens, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{1: st.ID, 2: st.ID}})
	if err != nil || len(ens) != 1 {
		t.Fatalf("%+v %v", ens, err)
	}
	en := ens[0]
	ls, _ := e.s.Lines(en.ID)
	if en.Mode != "linked" || en.SaleRef != "a" || en.TotalMinor != 3000 || len(ls) != 1 || ls[0].LineNo != 1 || ls[0].AmountMinor != 3000 {
		t.Fatalf("%+v %+v", en, ls)
	}
	if _, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{1: st.ID}}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("same sale twice: %v", err)
	}
}

func TestCreateLinkedNeedsOneAssignedServiceLine(t *testing.T) {
	e := newEnv(t, "GB")
	catalogFor(e)
	_ = e.s.SetCategories([]string{"svc"})
	e.f.SetView("sales.receipts.v1", []map[string]any{sale("a", "2026-11-27 09:00:00", "u1", 0)})
	st := mustStaff(t, e, "Ann")
	for _, as := range []map[int]string{{}, {1: ""}, {2: st.ID}} {
		if _, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: as}); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("assign %v: %v", as, err)
		}
	}
	if e.s.CountEntries() != 0 {
		t.Fatal("nothing written")
	}
}

func TestCreateLinkedVariantLineCountsAsServiceAndNoCategoryMeansAll(t *testing.T) {
	e := newEnv(t, "GB")
	catalogFor(e)
	r := sale("a", "2026-11-27 09:00:00", "u1", 0)
	r["lines"] = []map[string]any{{"line_no": 1, "item_id": "", "name": "Cut M", "quantity": 1, "total_minor": 3000}}
	e.f.SetView("sales.receipts.v1", []map[string]any{r})
	_ = e.s.SetCategories([]string{"svc"})
	st := mustStaff(t, e, "Ann")
	if ens, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{1: st.ID}}); err != nil || len(ens) != 1 {
		t.Fatalf("variant line: %+v %v", ens, err)
	}
	e2 := newEnv(t, "GB")
	catalogFor(e2)
	e2.f.SetView("sales.receipts.v1", []map[string]any{sale("a", "2026-11-27 09:00:00", "u1", 0)})
	st2 := mustStaff(t, e2, "Ann")
	ens, err := e2.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{1: st2.ID, 2: st2.ID}})
	if err != nil || len(ens) != 1 || ens[0].TotalMinor != 5000 {
		t.Fatalf("no category chosen = every line: %+v %v", ens, err)
	}
}

func TestCreateLinkedSecondPartialSaveDoesNotCountTipTwice(t *testing.T) {
	e := newEnv(t, "GB")
	catalogFor(e)
	r := sale("a", "2026-11-27 09:00:00", "u1", 400)
	r["lines"] = []map[string]any{
		{"line_no": 1, "item_id": "s1", "name": "Cut", "quantity": 1, "total_minor": 3000},
		{"line_no": 2, "item_id": "s1", "name": "Cut", "quantity": 1, "total_minor": 2000}}
	e.f.SetView("sales.receipts.v1", []map[string]any{r})
	a, b := mustStaff(t, e, "Ann"), mustStaff(t, e, "Bob")
	if _, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{1: a.ID}}); err != nil {
		t.Fatal(err)
	}
	ens, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "a", Assign: map[int]string{2: b.ID}})
	if err != nil || len(ens) != 1 || ens[0].TipMinor != 0 || ens[0].TotalMinor != 2000 {
		t.Fatalf("tip already carried by the first entry: %+v %v", ens, err)
	}
}

func TestDayListForCashierShowsOwnEntriesOnly(t *testing.T) {
	e := newEnv(t, "GB")
	st := mustStaff(t, e, "Ann")
	own := store.Actor{UserID: "u1"}
	if _, err := e.s.CreateFree(own, free(st.ID, 1000, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.CreateFree(store.Actor{UserID: "u2"}, free(st.ID, 2000, 0)); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.DayListFor(own, "2026-11-27"); len(got) != 1 || got[0].AuthorUserID != "u1" {
		t.Fatalf("cashier: %+v", got)
	}
	if got, _ := e.s.DayListFor(boss, "2026-11-27"); len(got) != 2 {
		t.Fatalf("manager sees all: %+v", got)
	}
	if got, _ := e.s.DayListFor(store.Actor{NoSignIn: true}, "2026-11-27"); len(got) != 2 {
		t.Fatalf("no sign-in = no role limits: %+v", got)
	}
}
