package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func TestLedgerConservationRapid(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		side := rapid.SampledFrom([]string{"BUY", "SELL"}).Draw(t, "side")
		revisions := rapid.IntRange(1, 20).Draw(t, "revisions")
		var state executionState
		var position, cash int64
		for i := 1; i <= revisions; i++ {
			qty := rapid.Int64Range(1, 100000).Draw(t, fmt.Sprintf("qty/%d", i))
			price := rapid.Int64Range(1, 100000).Draw(t, fmt.Sprintf("price/%d", i))
			kind := execution
			if i > 1 {
				kind = rapid.SampledFrom([]string{correction, execution}).Draw(t, fmt.Sprintf("kind/%d", i))
			}
			next, delta, err := advance(state, event{
				OrderID: "O17", Revision: int64(i), Type: kind, Side: side, Qty: qty, PriceMinor: price,
			}, effect{position, cash})
			if err != nil {
				t.Fatal(err)
			}
			state = next
			position += delta.Position
			cash += delta.Cash
			wantPosition, wantCash := qty, -(qty * price)
			if side == "SELL" {
				wantPosition, wantCash = -qty, qty*price
			}
			if position != wantPosition || cash != wantCash || state.effect() != (effect{wantPosition, wantCash}) {
				t.Fatalf("revision %d ledger=(%d,%d), state=%+v, want=(%d,%d)", i, position, cash, state, wantPosition, wantCash)
			}
		}
		next, delta, err := advance(state, event{
			OrderID: "O17", Revision: state.Revision + 1, Type: cancel,
		}, effect{position, cash})
		if err != nil || position+delta.Position != 0 || cash+delta.Cash != 0 || next.effect() != (effect{}) {
			t.Fatalf("cancel state %+v, delta %+v, error %v", next, delta, err)
		}
	})
}

func TestMmapSpansRapid(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		lines := rapid.SliceOfN(rapid.StringMatching("[a-z]{1,80}"), 0, 50).Draw(t, "lines")
		workers := rapid.IntRange(1, 100).Draw(t, "workers")
		data := []byte(strings.Join(lines, "\n"))
		if len(lines) > 0 && rapid.Bool().Draw(t, "trailing newline") {
			data = append(data, '\n')
		}
		var got [][]byte
		end := 0
		for _, s := range splitFile(data, workers) {
			if s.start != end || s.end <= s.start || s.end > len(data) {
				t.Fatalf("bad span %+v after byte %d, length %d", s, end, len(data))
			}
			if s.end < len(data) && data[s.end-1] != '\n' {
				t.Fatalf("span %+v ends inside a line", s)
			}
			if err := walkLines(data[s.start:s.end], s.start, func(line []byte, offset int) error {
				if !bytes.Equal(data[offset:offset+len(line)], line) {
					t.Fatalf("incorrect source offset %d", offset)
				}
				got = append(got, line)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			end = s.end
		}
		if end != len(data) || len(got) != len(lines) {
			t.Fatalf("covered %d/%d bytes, %d/%d lines", end, len(data), len(got), len(lines))
		}
		for i, line := range lines {
			if string(got[i]) != line {
				t.Fatalf("line %d: got %q, want %q", i, got[i], line)
			}
		}
	})
}
