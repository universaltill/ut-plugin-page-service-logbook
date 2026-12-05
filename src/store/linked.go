package store

import (
	"encoding/json"
	"sort"
	"strings"
)

// Receipt is the part of a sales.receipts.v1 row the logbook uses.
type Receipt struct {
	ID           string        `json:"id"`
	ReceiptNo    string        `json:"receipt_no"`
	SaleType     string        `json:"sale_type"`
	BusinessDate string        `json:"business_date"`
	Currency     string        `json:"currency"`
	TotalMinor   int64         `json:"total_minor"`
	TipMinor     int64         `json:"tip_minor"`
	CreatedAt    string        `json:"created_at"`
	CashierID    string        `json:"cashier_id"`
	FiscalSigned bool          `json:"fiscal_signed"`
	Lines        []ReceiptLine `json:"lines"`
	Payments     []Payment     `json:"payments"`
	// FromMain marks a receipt only the main till holds (replica picker).
	FromMain bool `json:"-"`
}

// ReceiptLine is one sold line (total tax included).
type ReceiptLine struct {
	LineNo     int     `json:"line_no"`
	ItemID     string  `json:"item_id"`
	Name       string  `json:"name"`
	Quantity   float64 `json:"quantity"`
	TotalMinor int64   `json:"total_minor"`
}

// Payment is one tender of a receipt.
type Payment struct {
	MethodID    string `json:"method_id"`
	AmountMinor int64  `json:"amount_minor"`
	TipMinor    int64  `json:"tip_minor"`
}

// PaymentType: cash when the largest payment is cash, else card (documented
// limitation for mixed sales, BA #3702).
func (r Receipt) PaymentType() string {
	var best Payment
	for _, p := range r.Payments {
		if p.AmountMinor > best.AmountMinor {
			best = p
		}
	}
	if best.MethodID == "cash" {
		return "cash"
	}
	return "card"
}

func (s *Store) receiptsRaw(daysAgo int) ([]Receipt, error) {
	var all []Receipt
	for off := 0; off < 1000; off += 100 {
		raw, err := s.h.Views().Query("sales.receipts.v1", map[string]int{"days_ago": daysAgo, "offset": off, "limit": 100})
		if err != nil {
			return nil, err
		}
		var page []Receipt
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < 100 {
			break
		}
	}
	return all, nil
}

// linkedLines is line_no -> true for receipt lines already carried by a
// current entry of that sale (linked entries keep the receipt's line_no).
func (s *Store) linkedLines(saleID string) (map[int]bool, error) {
	rows, err := s.h.DB().Query(`SELECT l.line_no FROM entry_lines l JOIN entries e ON e.id = l.entry_id
		WHERE e.sale_ref = ? AND `+currentWhere, saleID)
	if err != nil {
		return nil, err
	}
	m := map[int]bool{}
	for _, r := range rows {
		m[int(num(r, "line_no"))] = true
	}
	return m, nil
}

// MainState says how the main till's receipts fared in a replica's picker.
type MainState string

const (
	// MainOK: merged, not asked (main till, not today, old core) or switched
	// off in core: nothing to tell the operator.
	MainOK MainState = ""
	// MainUnreachable: core asked the main and got no usable answer; the
	// picker shows only this till's own sales plus a notice.
	MainUnreachable MainState = "unreachable"
)

// MainReceiptsView is the core read view of the main till's receipts.
const MainReceiptsView = "sales.receipts.main.v1"

// mainReceipts asks core's sales.receipts.main.v1 (ut-docs#3707): a replica's
// view of the main till's sales of today. Core answers an array of exactly one
// row {"receipts":[...],"truncated":bool,"unavailable":bool[,"reason":...]}.
// unavailable with reason "disabled" (core switch off) is silent; any other
// unavailable, or an unreadable answer, is MainUnreachable. A view core does
// not know (older till) is silent. Only a replica, only today, never on the
// sale path.
func (s *Store) mainReceipts(daysAgo int) ([]Receipt, MainState) {
	if daysAgo != 0 || !s.IsReplica() {
		return nil, MainOK
	}
	raw, err := s.h.Views().Query(MainReceiptsView, map[string]int{"limit": 100})
	if err != nil {
		return nil, MainOK
	}
	var rows []struct {
		Receipts    []Receipt `json:"receipts"`
		Unavailable bool      `json:"unavailable"`
		Reason      string    `json:"reason"`
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 1 {
		return nil, MainUnreachable
	}
	o := rows[0]
	if o.Unavailable {
		if o.Reason == "disabled" {
			return nil, MainOK
		}
		return nil, MainUnreachable
	}
	return o.Receipts, MainOK
}

// Receipts is ReceiptsMerged without the main-till state.
func (s *Store) Receipts(daysAgo int) ([]Receipt, error) {
	rs, _, err := s.ReceiptsMerged(daysAgo)
	return rs, err
}

// ReceiptsMerged lists the sales a linked entry may pick from, one business
// day (0-31 days ago): only completed sales (never returns), only fiscally
// signed ones where the country forces linked entry (DE/TR), and without the
// ones whose lines are all linked already. A till lists the sales it rang
// itself; a replica also lists today's sales of the main till when core can
// reach it (own first, deduplicated by sale id, main-only ones flagged). The
// main stays authoritative at save (Apply).
func (s *Store) ReceiptsMerged(daysAgo int) ([]Receipt, MainState, error) {
	if daysAgo < 0 || daysAgo > 31 {
		return nil, MainOK, ErrInvalid
	}
	all, err := s.receiptsRaw(daysAgo)
	if err != nil {
		return nil, MainOK, err
	}
	extra, state := s.mainReceipts(daysAgo)
	seen := map[string]bool{}
	for _, r := range all {
		seen[r.ID] = true
	}
	for _, r := range extra {
		if r.ID != "" && !seen[r.ID] {
			seen[r.ID] = true
			r.FromMain = true
			all = append(all, r)
		}
	}
	signedOnly := MoneyEntryForced(s.Country())
	var out []Receipt
	for _, r := range all {
		if r.SaleType != "sale" || (signedOnly && !r.FiscalSigned) {
			continue
		}
		done, err := s.linkedLines(r.ID)
		if err != nil {
			return nil, state, err
		}
		open := 0
		for _, l := range r.Lines {
			if !done[l.LineNo] {
				open++
			}
		}
		if open == 0 && len(r.Lines) > 0 {
			continue
		}
		out = append(out, r)
	}
	return out, state, nil
}

// LinkInput names the sale and who did which line. It carries NO money: the
// amounts are read again from the view (a posted amount does not exist here).
type LinkInput struct {
	SaleID  string
	DaysAgo int
	Assign  map[int]string // receipt line_no -> staff id
	TipTo   string         // staff id; default: staff of the first line
}

// CreateLinked writes one entry per distinct staff member (same sale_ref).
// All or nothing: every group is built and validated (staff, lines, amounts:
// a negative line, such as a discount line, refuses the sale) before the
// first write; a write error undoes the entries already written; forwarding
// starts only once every entry is stored.
func (s *Store) CreateLinked(a Actor, in LinkInput) ([]Entry, error) {
	offered, err := s.Receipts(in.DaysAgo)
	if err != nil {
		return nil, err
	}
	var rc *Receipt
	for i := range offered {
		if offered[i].ID == in.SaleID {
			rc = &offered[i]
		}
	}
	if rc == nil {
		// not offered: unknown, a return, unsigned in DE/TR, or fully linked
		if all, _ := s.receiptsRaw(in.DaysAgo); containsSale(all, in.SaleID) {
			if done, _ := s.linkedLines(in.SaleID); len(done) > 0 {
				return nil, ErrConflict
			}
		}
		return nil, ErrInvalid
	}
	if rc.TipMinor < 0 || rc.TipMinor > MaxMinor {
		return nil, ErrInvalid
	}
	done, err := s.linkedLines(rc.ID)
	if err != nil {
		return nil, err
	}
	isService, err := s.serviceChecker()
	if err != nil {
		return nil, err
	}
	type group struct {
		lines []LineInput
		nos   []int
	}
	groups := map[string]*group{}
	var order []string
	first := ""
	pending := 0 // service lines no entry carries yet
	for _, l := range rc.Lines {
		if done[l.LineNo] || !isServiceLine(isService, l) {
			continue // claimed already, or not a service (never logged)
		}
		pending++
		sid := in.Assign[l.LineNo]
		if sid == "" {
			continue // "Nobody": left out
		}
		if _, err := s.ActiveStaff(sid); err != nil {
			return nil, ErrInvalid
		}
		if first == "" {
			first = sid
		}
		g := groups[sid]
		if g == nil {
			g = &group{}
			groups[sid] = g
			order = append(order, sid)
		}
		q := 1
		if l.Quantity >= 1 && l.Quantity <= 999 && l.Quantity == float64(int(l.Quantity)) {
			q = int(l.Quantity)
		}
		g.lines = append(g.lines, LineInput{ItemID: l.ItemID, Name: clip(l.Name, 120), Qty: q, AmountMinor: l.TotalMinor, StaffID: sid})
		g.nos = append(g.nos, l.LineNo)
	}
	if pending == 0 {
		return nil, ErrConflict // every service line is logged already
	}
	if len(order) == 0 {
		return nil, ErrInvalid // at least one line needs someone
	}
	for _, sid := range order {
		if err := validLines(groups[sid].lines); err != nil || sumLines(groups[sid].lines) > MaxMinor {
			return nil, ErrInvalid
		}
	}
	tipTo := in.TipTo
	if tipTo == "" {
		tipTo = first
	}
	if rc.TipMinor > 0 && !s.tipCarried(rc.ID) { // a sale's tip rides on one entry only
		if _, err := s.ActiveStaff(tipTo); err != nil {
			return nil, ErrInvalid
		}
		if groups[tipTo] == nil {
			groups[tipTo] = &group{}
			order = append(order, tipTo)
		}
	} else {
		tipTo = ""
	}
	sort.Strings(order)
	var written []string
	forward := false
	for _, sid := range order {
		g := groups[sid]
		e := Entry{ID: s.h.IDs().NewID(), OriginTill: LocalTill, AuthorUserID: a.UserID, StaffID: sid,
			BusinessDate: rc.BusinessDate, Currency: rc.Currency, Payment: rc.PaymentType(), TotalMinor: sumLines(g.lines),
			SaleRef: rc.ID, Mode: "linked", CreatedAt: s.now()}
		if tipTo != "" && sid == tipTo {
			e.TipMinor = rc.TipMinor
		}
		fwd, err := s.insert(e, g.lines, g.nos)
		if err != nil {
			s.removeEntry(e.ID) // its lines may have landed
			for _, id := range written {
				s.removeEntry(id)
			}
			return nil, err
		}
		forward = forward || fwd
		written = append(written, e.ID)
	}
	out := make([]Entry, 0, len(written))
	for _, id := range written {
		if forward {
			s.ForwardEntry(id)
		}
		got, _ := s.GetEntry(id)
		out = append(out, got)
	}
	return out, nil
}

// tipCarried: a current entry of the sale already carries its tip.
func (s *Store) tipCarried(saleID string) bool {
	rows, err := s.h.DB().Query("SELECT 1 AS n FROM entries e WHERE e.sale_ref = ? AND e.tip_minor > 0 AND "+currentWhere, saleID)
	return err != nil || len(rows) > 0 // unreadable: assume carried, never count a tip twice
}

// serviceChecker answers "is this sold line a service?": an item of the
// logbook's chosen categories (none chosen = every item). A variant line
// (empty item id) counts as a service.
// isServiceLine: a negative line (discount, refund, with or without an item)
// is never a service.
func isServiceLine(isService func(string) bool, l ReceiptLine) bool {
	if l.TotalMinor < 0 {
		return false
	}
	return isService(l.ItemID)
}

func (s *Store) serviceChecker() (func(itemID string) bool, error) {
	chosen := map[string]bool{}
	for _, c := range s.EffectiveCategories() {
		chosen[c] = true
	}
	if len(chosen) == 0 {
		return func(string) bool { return true }, nil
	}
	cat := map[string]string{}
	for off := 0; off < 20000; off += 500 {
		raw, err := s.h.Views().Query("catalog.items.v1", map[string]int{"offset": off, "limit": 500})
		if err != nil {
			return nil, err
		}
		var page []struct {
			ID         string `json:"id"`
			CategoryID string `json:"category_id"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, err
		}
		for _, it := range page {
			cat[it.ID] = it.CategoryID
		}
		if len(page) < 500 {
			break
		}
	}
	return func(id string) bool { return id == "" || chosen[cat[id]] }, nil
}

// RecentSales is the "Log this" list: today's sales this till can see (a
// replica also the main's), newest first, at most n. With an operator id only
// that cashier's sales. Each sale's Lines are only the service lines no entry
// carries yet; a sale with none left is not listed.
func (s *Store) RecentSales(operatorID string, n int) ([]Receipt, error) {
	rs, err := s.Receipts(0)
	if err != nil {
		return nil, err
	}
	isService, err := s.serviceChecker()
	if err != nil {
		return nil, err
	}
	var out []Receipt
	for _, r := range rs {
		if operatorID != "" && r.CashierID != operatorID {
			continue
		}
		done, err := s.linkedLines(r.ID)
		if err != nil {
			return nil, err
		}
		var open []ReceiptLine
		for _, l := range r.Lines {
			if !done[l.LineNo] && isServiceLine(isService, l) {
				open = append(open, l)
			}
		}
		if len(open) == 0 {
			continue
		}
		r.Lines = open
		out = append(out, r)
	}
	key := func(r Receipt) string { return strings.Replace(r.CreatedAt, "T", " ", 1) }
	sort.SliceStable(out, func(i, j int) bool { return key(out[i]) > key(out[j]) })
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out, nil
}

func containsSale(rs []Receipt, id string) bool {
	for _, r := range rs {
		if r.ID == id {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
