package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

const (
	execution  = "EXECUTION"
	correction = "CORRECTION"
	cancel     = "CANCEL"
)

type event struct {
	EventID     string `json:"event_id"`
	OrderID     string `json:"order_id"`
	ExecutionID string `json:"execution_id"`
	Revision    int64  `json:"revision"`
	Type        string `json:"type"`
	Side        string `json:"side,omitempty"`
	Qty         int64  `json:"qty,omitempty"`
	PriceMinor  int64  `json:"price_minor,omitempty"`
}

type effect struct {
	Position int64
	Cash     int64
}

type executionState struct {
	Revision int64
	Status   string
	OrderID  string
	Side     string
	Qty      int64
	Price    *int64
}

func (s executionState) effect() effect {
	if s.Price == nil {
		return effect{}
	}
	if s.Side == "SELL" {
		return effect{Position: -s.Qty, Cash: s.Qty * *s.Price}
	}
	return effect{Position: s.Qty, Cash: -s.Qty * *s.Price}
}

func decodeEvent(line []byte) (event, error) {
	var e event
	if err := json.Unmarshal(line, &e); err != nil {
		return e, err
	}
	if err := checkEventKeys(line); err != nil {
		return e, err
	}
	if e.EventID == "" || e.OrderID == "" || e.ExecutionID == "" ||
		e.Revision < 1 || e.Revision == math.MaxInt64 {
		return e, fmt.Errorf("missing identity or invalid revision")
	}
	if e.Type == cancel {
		return e, nil
	}
	if e.Type != execution && e.Type != correction {
		return e, fmt.Errorf("unknown event type %q", e.Type)
	}
	if e.Side != "BUY" && e.Side != "SELL" {
		return e, fmt.Errorf("unknown side %q", e.Side)
	}
	if e.Qty < 1 || e.PriceMinor < 1 || e.Qty > math.MaxInt64/e.PriceMinor {
		return e, fmt.Errorf("invalid or overflowing quantity and price")
	}
	return e, nil
}

func checkEventKeys(line []byte) error {
	keys := [...]string{"event_id", "order_id", "execution_id", "revision", "type", "side", "qty", "price_minor"}
	decoder := json.NewDecoder(bytes.NewReader(line))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return fmt.Errorf("event must be a JSON object")
	}
	seen := make(map[string]struct{}, len(keys))
	var value json.RawMessage
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key := token.(string)
		// Match struct fields the same way encoding/json does, including aliases.
		for _, name := range keys {
			if strings.EqualFold(key, name) {
				key = name
				break
			}
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("ambiguous JSON field %q", key)
		}
		seen[key] = struct{}{}
		if err := decoder.Decode(&value); err != nil {
			return err
		}
	}
	return nil
}

func advance(old executionState, e event, booked effect) (executionState, effect, error) {
	if e.Revision != old.Revision+1 {
		return old, effect{}, fmt.Errorf("expected revision %d", old.Revision+1)
	}
	if old.Revision == 0 && e.Type != execution {
		return old, effect{}, fmt.Errorf("execution must start with EXECUTION")
	}
	if old.Status == "CANCELLED" || old.Revision > 0 && old.OrderID != e.OrderID ||
		old.Revision > 0 && e.Type != cancel && old.Side != e.Side {
		return old, effect{}, fmt.Errorf("execution is cancelled or its order/side changed")
	}
	next := executionState{
		Revision: e.Revision,
		OrderID:  e.OrderID,
		Side:     old.Side,
		Status:   "CANCELLED",
	}
	if e.Type == cancel {
		return next, effect{
			Position: -booked.Position,
			Cash:     -booked.Cash,
		}, nil
	}

	next.Status = "ACTIVE"
	next.Side = e.Side
	next.Qty = e.Qty
	next.Price = &e.PriceMinor

	target := next.effect()
	return next, effect{
		Position: target.Position - booked.Position,
		Cash:     target.Cash - booked.Cash,
	}, nil
}
