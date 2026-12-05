package app

import (
	"fmt"
	"strings"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/export"
	"github.com/universaltill/ut-plugin-page-service-logbook/src/store"
	"github.com/universaltill/ut-plugin-page-service-logbook/src/views"
)

// maxRecentSales is how many sales "Log this" offers.
const maxRecentSales = 5

// operatorID is the signed-in user (the core stamp), "" with sign-in off.
func (q ask) operatorID() string {
	if q.Operator == nil {
		return ""
	}
	return q.Operator.UserID
}

// salesScope is whose sales "Log this" offers: a manager (holds reports) and
// a till with sign-in off see everyone's; a cashier only the ones rung by self.
func (a *App) salesScope(q ask) string {
	if q.manager() {
		return ""
	}
	return q.operatorID()
}

func pickLabel(r store.Receipt, decimals int) string {
	return fmt.Sprintf("%s  %s  %s %s", r.ReceiptNo, hhmm(r.CreatedAt), export.Decimal(r.TotalMinor, decimals), r.Currency)
}

// defaultStaff is the staff member preselected for a service line: the one
// linked to the operator, else the only active member, else none (Nobody).
func defaultStaff(staff []store.Staff, q ask) string {
	if id := meStaff(staff, q); id != "" {
		return id
	}
	if len(staff) == 1 {
		return staff[0].ID
	}
	return ""
}

// lastDoc is "Log this" (ADR-0149 §6 overlay from the sell screen's Plugin
// actions strip): the latest sale preselected, one staff select per service
// line, Save. Nothing here writes core sales.
func (a *App) lastDoc(q ask, notice []any) (views.Doc, error) {
	d := views.Doc{Title: views.K("service_logbook.last.title")}
	d.Components = append(d.Components, notice...)
	staff, synced, err := a.S.Picker()
	if err != nil {
		return d, err
	}
	if !synced {
		d.Components = append(d.Components, views.Notice("warn", "service_logbook.log.not_synced"))
		return d, nil
	}
	if len(staff) == 0 {
		if q.manager() {
			d.Components = append(d.Components, views.Empty("service_logbook.log.nostaff.title", "service_logbook.log.nostaff.body"))
		} else {
			d.Components = append(d.Components, views.Empty("service_logbook.last.empty.title", "service_logbook.log.nostaff.cashier"))
		}
		return d, nil
	}
	sales, err := a.S.RecentSales(a.salesScope(q), maxRecentSales)
	if err != nil {
		return d, err
	}
	if len(sales) == 0 {
		d.Components = append(d.Components, views.Empty("service_logbook.last.empty.title", "service_logbook.last.empty.body"),
			views.Button("other_entry", "service_logbook.last.other_entry", "secondary"))
		return a.dayList(d, q, staff)
	}
	pick := sales[0]
	for _, s := range sales {
		if s.ID == q.formStr("sale") {
			pick = s
		}
	}
	shop, _ := a.S.Shop()
	opts := make([]views.Opt, 0, len(sales))
	for _, s := range sales {
		opts = append(opts, views.Opt{Value: s.ID, Label: pickLabel(s, shop.Decimals)})
	}
	staffOpts := append(a.staffOpts(staff), views.Opt{Value: "", LabelKey: "service_logbook.last.nobody"})
	sel := defaultStaff(staff, q)
	// Compact for a small overlay: no table, no help paragraph; one row per
	// service line (name + amount as the label, a staff select), Save right
	// after.
	fields := []map[string]any{views.SelectL("sale", pickLabel(pick, shop.Decimals), []views.Opt{{Value: pick.ID, Label: pick.ReceiptNo}}, pick.ID)}
	n := 0
	for _, l := range pick.Lines {
		if n >= 40 {
			break
		}
		label := fmt.Sprintf("%s  %s", l.Name, export.Decimal(l.TotalMinor, shop.Decimals))
		if l.Quantity > 1 {
			label = fmt.Sprintf("%s x%v  %s", l.Name, l.Quantity, export.Decimal(l.TotalMinor, shop.Decimals))
		}
		fields = append(fields, views.SelectL(fmt.Sprintf("line_%d", l.LineNo), label, staffOpts, sel))
		n++
	}
	if pick.TipMinor > 0 {
		// "" is what CreateLinked maps to the staff of the first assigned line.
		tipOpts := append(a.staffOpts(staff), views.Opt{Value: "", LabelKey: "service_logbook.last.tip_first_line"})
		fields = append(fields, views.SelectV("tip_to", "service_logbook.link.tip_to", tipOpts, ""))
	}
	d.Components = append(d.Components, views.Form("last_save", "service_logbook.log.save", fields...))
	// Choosing another sale comes after Save: the newest is the common case
	// and Save must be on screen first in a small overlay.
	if len(sales) > 1 {
		d.Components = append(d.Components, views.Form("last_pick", "service_logbook.last.pick",
			views.Select("sale", "service_logbook.link.sale", opts, pick.ID)))
	}
	d.Components = append(d.Components, views.Button("other_entry", "service_logbook.last.other_entry", "secondary"))
	return a.dayList(d, q, staff)
}

func hhmm(created string) string {
	created = strings.Replace(created, "T", " ", 1)
	if len(created) >= 16 {
		return created[11:16]
	}
	return ""
}

// lastAction answers the posts of the "Log this" page. The free and linked
// forms of "Other entry" and the day list's change forms post to this view
// too (the page's route is the page's view), so they go to the entry handler.
func (a *App) lastAction(q ask) map[string]any {
	redraw := func(level, key string) map[string]any {
		doc, err := a.lastDoc(q, []any{views.Notice(level, key)})
		if err != nil {
			return unavailable()
		}
		return views.Answer(doc)
	}
	switch q.Action {
	case "last_pick":
		return a.render(q, nil)
	case "other_entry":
		doc, err := a.entryDoc(q, nil, nil)
		if err != nil {
			return unavailable()
		}
		return views.Answer(doc)
	case "last_save":
		assign := map[int]string{}
		for k := range q.Form {
			var no int
			if _, err := fmt.Sscanf(k, "line_%d", &no); err == nil && fmt.Sprintf("line_%d", no) == k {
				assign[no] = q.formStr(k)
			}
		}
		if _, err := a.S.CreateLinked(q.actor(), store.LinkInput{SaleID: q.formStr("sale"), Assign: assign, TipTo: q.formStr("tip_to")}); err != nil {
			switch err {
			case store.ErrConflict:
				return redraw("error", "service_logbook.err.conflict")
			case store.ErrInvalid:
				return redraw("error", "service_logbook.err.invalid")
			case store.ErrForbidden:
				return redraw("error", "service_logbook.err.forbidden")
			}
			return unavailable()
		}
		return redraw("info", "service_logbook.last.saved")
	}
	return a.entryAction(q)
}
