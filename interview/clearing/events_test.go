package main

import (
	"encoding/json"
	"testing"
)

func TestApplyExecutionHistory(t *testing.T) {
	t.Parallel()
	var state executionState
	var booked effect
	for _, step := range []struct {
		kind     string
		qty      int64
		price    int64
		position int64
		cash     int64
	}{
		{"EXECUTION", 20, 1000, 20, -20000},
		{"CORRECTION", 25, 1000, 5, -5000},
		{"CORRECTION", 30, 1100, 5, -8000},
		{"EXECUTION", 40, 1000, 10, -7000},
		{"CANCEL", 0, 0, -40, 40000},
	} {
		e := event{EventID: "ev", ExecutionID: "E2", OrderID: "O17", Side: "BUY",
			Revision: state.Revision + 1, Type: step.kind, Qty: step.qty, PriceMinor: step.price}
		next, delta, err := advance(state, e, booked)
		if err != nil || delta != (effect{step.position, step.cash}) {
			t.Fatalf("%s: delta %+v, err %v", step.kind, delta, err)
		}
		state = next
		booked.Position += delta.Position
		booked.Cash += delta.Cash
	}
	if state.Status != "CANCELLED" || state.effect() != (effect{}) || booked != (effect{}) {
		t.Fatalf("cancelled state: %+v", state)
	}
}

func TestSellAndExecutionIdentity(t *testing.T) {
	t.Parallel()
	e := event{ExecutionID: "E2", EventID: "ev", OrderID: "O17", Side: "SELL",
		Revision: 1, Type: "EXECUTION", Qty: 4, PriceMinor: 1000}
	state, delta, err := advance(executionState{}, e, effect{})
	if err != nil || delta != (effect{-4, 4000}) {
		t.Fatalf("sell: %+v, %v", delta, err)
	}
	e.Type, e.Revision, e.OrderID = "CORRECTION", 2, "other-order"
	if _, _, err := advance(state, e, delta); err == nil {
		t.Fatal("accepted changed order ID")
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	t.Parallel()
	base := event{ExecutionID: "E2", EventID: "ev", OrderID: "O17", Side: "BUY",
		Revision: 1, Type: "EXECUTION", Qty: 25, PriceMinor: 1000}
	for _, change := range []func(*event){
		func(e *event) { e.PriceMinor = -1 },
		func(e *event) { e.Side = "UNKNOWN" },
		func(e *event) { e.Revision = 0 },
		func(e *event) { e.EventID = "" },
		func(e *event) { e.Qty = 1 << 62 },
	} {
		e := base
		change(&e)
		data, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeEvent(data); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
}

func TestParseRejectsAmbiguousKeys(t *testing.T) {
	t.Parallel()
	const identity = `"event_id":"ev","execution_id":"E2","order_id":"O17","revision":1,`
	const execution = `"type":"EXECUTION","side":"BUY","qty":20,"price_minor":1000`
	for _, extra := range []string{`"Execution_id":"other",`, `"qty":null,`, `"ſide":"SELL",`} {
		if _, err := decodeEvent([]byte("{" + identity + extra + execution + "}")); err == nil {
			t.Errorf("accepted ambiguous field %s", extra)
		}
	}
}
