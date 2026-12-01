//go:build !wasip1

package store_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/universaltill/ut-plugin-page-service-logbook/src/store"
)

func ids(rs []store.Receipt) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

func oneRow(rs ...map[string]any) []map[string]any {
	return []map[string]any{{"receipts": rs, "truncated": false, "unavailable": false}}
}

func replicaEnv(t *testing.T) env {
	e := newEnv(t, "GB")
	e.f.Role = "replica"
	e.f.SetView("sales.receipts.v1", []map[string]any{receipt("own1", false, 0, cashPay(5000)), receipt("both", false, 0, cashPay(5000))})
	return e
}

func TestReplicaPickerMergesMainReceiptsAndDedups(t *testing.T) {
	e := replicaEnv(t)
	e.f.SetView("sales.receipts.main.v1", oneRow(receipt("both", false, 0, cashPay(5000)), receipt("main1", false, 0, cashPay(5000))))
	got, state, err := e.s.ReceiptsMerged(0)
	if err != nil || state != store.MainOK {
		t.Fatalf("state %q err %v", state, err)
	}
	if want := []string{"own1", "both", "main1"}; len(got) != 3 || got[0].ID != want[0] || got[1].ID != want[1] || got[2].ID != want[2] {
		t.Fatalf("merged ids = %v, want %v", ids(got), want)
	}
	if got[0].FromMain || got[1].FromMain || !got[2].FromMain {
		t.Fatalf("only main1 is main-only: %+v", got)
	}
}

func TestReplicaFallsBackToOwnWhenMainUnavailable(t *testing.T) {
	e := replicaEnv(t)
	e.f.SetView("sales.receipts.main.v1", json.RawMessage(coreUnreachable))
	got, state, err := e.s.ReceiptsMerged(0)
	if err != nil || state != store.MainUnreachable || len(got) != 2 {
		t.Fatalf("unreachable: ids %v state %q err %v", ids(got), state, err)
	}
	// the core switch is off: silent, own receipts only
	e.f.SetView("sales.receipts.main.v1", json.RawMessage(coreFlagOff))
	got, state, _ = e.s.ReceiptsMerged(0)
	if state != store.MainOK || len(got) != 2 {
		t.Fatalf("disabled: ids %v state %q", ids(got), state)
	}
	// an older core without the view: silent too
	e.f.ViewErr["sales.receipts.main.v1"] = errors.New("unknown view")
	got, state, _ = e.s.ReceiptsMerged(0)
	if state != store.MainOK || len(got) != 2 {
		t.Fatalf("no view: ids %v state %q", ids(got), state)
	}
	// a host error that is a timeout/offline answer
	e.f.ViewErr["sales.receipts.main.v1"] = nil
	e.f.SetView("sales.receipts.main.v1", "garbage")
	if _, state, _ = e.s.ReceiptsMerged(0); state != store.MainUnreachable {
		t.Fatalf("unreadable answer = %q, want unreachable", state)
	}
}

func TestMainViewOnlyForTodayOnReplica(t *testing.T) {
	e := replicaEnv(t)
	e.f.SetView("sales.receipts.main.v1", oneRow(receipt("main1", false, 0, cashPay(5000))))
	if got, _, _ := e.s.ReceiptsMerged(1); len(got) != 2 {
		t.Fatalf("yesterday never asks main: %v", ids(got))
	}
	e.f.Role = "main"
	e.s.BeginEvent()
	if got, _, _ := e.s.ReceiptsMerged(0); len(got) != 2 {
		t.Fatalf("a main till never asks itself: %v", ids(got))
	}
}

func TestReplicaLinksMainOnlyReceipt(t *testing.T) {
	e := replicaEnv(t)
	e.f.SetView("sales.receipts.main.v1", oneRow(receipt("main1", false, 0, cashPay(5000))))
	// replicas take the mode from the config snapshot
	e.f.Snaps["config"] = []byte(`{"money_entry":"linked"}`)
	e.f.Snaps["staff"] = []byte(`{"staff":[{"id":"s1","display_name":"Ann"}]}`)
	got, err := e.s.CreateLinked(boss, store.LinkInput{SaleID: "main1", Assign: map[int]string{1: "s1", 2: "s1"}})
	if err != nil || len(got) != 1 || got[0].SaleRef != "main1" {
		t.Fatalf("link of a main-only receipt: %+v %v", got, err)
	}
	if len(e.f.Out) != 1 {
		t.Fatalf("queued for the main: %d", len(e.f.Out))
	}
}

func TestMainRechecksClaimOnApply(t *testing.T) {
	e := newEnv(t, "GB")
	e.f.SetView("sales.receipts.v1", []map[string]any{receipt("r1", false, 0, cashPay(5000))})
	seedStaff(t, e, "s1")
	if ae := e.s.Apply("tillB", linkedWire("b1", "s1", "r1", 5000, 0, 1, 2)); ae != nil {
		t.Fatalf("first claim: %v", ae)
	}
	if ae := e.s.Apply("tillC", linkedWire("c1", "s1", "r1", 5000, 0, 1, 2)); ae == nil || ae.Retry || ae.Reason != "already_linked" {
		t.Fatalf("second claim of r1 = %v, want terminal already_linked", ae)
	}
}

// Core's exact bytes for sales.receipts.main.v1: an array of ONE row.
const (
	coreAnswered    = `[{"receipts":[{"id":"main1","receipt_no":"Rmain1","sale_type":"sale","business_date":"2026-11-27","currency":"EUR","total_minor":5000,"tip_minor":0,"fiscal_signed":false,"lines":[{"line_no":1,"name":"Cut","quantity":1,"total_minor":5000}],"payments":[{"method_id":"cash","amount_minor":5000}]}],"truncated":false,"unavailable":false}]`
	coreFlagOff     = `[{"receipts":[],"truncated":false,"unavailable":true,"reason":"disabled"}]`
	coreUnreachable = `[{"receipts":[],"truncated":false,"unavailable":true,"reason":"unreachable"}]`
)

func TestCoreContract_OneRowWrapperIsUnwrapped(t *testing.T) {
	e := replicaEnv(t)
	e.f.SetView("sales.receipts.main.v1", json.RawMessage(coreAnswered))
	got, state, _ := e.s.ReceiptsMerged(0)
	if state != store.MainOK || len(got) != 3 || got[2].ID != "main1" || !got[2].FromMain {
		t.Fatalf("main1 from core's one-row answer: %v state %q", ids(got), state)
	}
}

func TestCoreContract_FlagOffSilentUnreachableNotice(t *testing.T) {
	e := replicaEnv(t)
	e.f.SetView("sales.receipts.main.v1", json.RawMessage(coreFlagOff))
	got, state, _ := e.s.ReceiptsMerged(0)
	if len(got) != 2 || state != store.MainOK {
		t.Fatalf("flag off: ids %v state %q, want own only, silent", ids(got), state)
	}
	e.f.SetView("sales.receipts.main.v1", json.RawMessage(coreUnreachable))
	got, state, _ = e.s.ReceiptsMerged(0)
	if len(got) != 2 || state != store.MainUnreachable {
		t.Fatalf("unreachable: ids %v state %q, want own only + notice", ids(got), state)
	}
}
