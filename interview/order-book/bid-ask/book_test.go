package bidask

import (
	"errors"
	"testing"
)

func TestBookTracksAggregatedBidAndAskLevels(t *testing.T) {
	book := newTestBook(t)

	mustAdd(t, book, Bid, 40, 10)
	mustAdd(t, book, Bid, 42, 5)
	mustAdd(t, book, Bid, 42, 3)
	mustAdd(t, book, Ask, 45, 7)
	mustAdd(t, book, Ask, 43, 4)

	assertBest(t, book, Bid, Quote{Price: 42, Quantity: 8}, true)
	assertBest(t, book, Ask, Quote{Price: 43, Quantity: 4}, true)

	quantity, ok := book.Depth(Bid, 42)
	if !ok || quantity != 8 {
		t.Fatalf("Depth(Bid, 42) = (%d, %v), want (8, true)", quantity, ok)
	}
}

func TestRemoveUpdatesBestPriceWhenLevelBecomesEmpty(t *testing.T) {
	book := newTestBook(t)
	mustAdd(t, book, Bid, 40, 10)
	mustAdd(t, book, Bid, 42, 8)

	if err := book.Remove(Bid, 42, 3); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	assertBest(t, book, Bid, Quote{Price: 42, Quantity: 5}, true)

	if err := book.Remove(Bid, 42, 5); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	assertBest(t, book, Bid, Quote{Price: 40, Quantity: 10}, true)
}

func TestCrossedReportsExecutableTopOfBook(t *testing.T) {
	book := newTestBook(t)
	if book.Crossed() {
		t.Fatal("empty book reported as crossed")
	}

	mustAdd(t, book, Bid, 60, 10)
	mustAdd(t, book, Ask, 61, 10)
	if book.Crossed() {
		t.Fatal("bid 60 and ask 61 reported as crossed")
	}

	mustAdd(t, book, Ask, 59, 5)
	if !book.Crossed() {
		t.Fatal("bid 60 and ask 59 did not report a crossed book")
	}
}

func TestBookRejectsInvalidUpdates(t *testing.T) {
	book := newTestBook(t)
	tests := []struct {
		name    string
		side    Side
		price   Price
		qty     Quantity
		wantErr error
	}{
		{name: "invalid side", side: Side(2), price: 50, qty: 1, wantErr: ErrInvalidSide},
		{name: "price below range", side: Bid, price: 0, qty: 1, wantErr: ErrInvalidPrice},
		{name: "price above range", side: Ask, price: 100, qty: 1, wantErr: ErrInvalidPrice},
		{name: "zero quantity", side: Bid, price: 50, wantErr: ErrInvalidQuantity},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := book.Add(tt.side, tt.price, tt.qty); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Add(%v, %d, %d) error = %v, want %v", tt.side, tt.price, tt.qty, err, tt.wantErr)
			}
		})
	}

	if err := book.Remove(Bid, 50, 1); !errors.Is(err, ErrInsufficientDepth) {
		t.Fatalf("Remove() error = %v, want ErrInsufficientDepth", err)
	}
}

func TestBookRejectsQuantityOverflow(t *testing.T) {
	book := newTestBook(t)
	mustAdd(t, book, Bid, 50, ^Quantity(0))

	if err := book.Add(Bid, 50, 1); !errors.Is(err, ErrQuantityOverflow) {
		t.Fatalf("Add() error = %v, want ErrQuantityOverflow", err)
	}
	assertBest(t, book, Bid, Quote{Price: 50, Quantity: ^Quantity(0)}, true)
}

func newTestBook(t *testing.T) *Book {
	t.Helper()

	book, err := New(Config{MinPrice: 1, MaxPrice: 99})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return book
}

func mustAdd(t *testing.T, book *Book, side Side, price Price, quantity Quantity) {
	t.Helper()

	if err := book.Add(side, price, quantity); err != nil {
		t.Fatalf("Add(%v, %d, %d) error = %v", side, price, quantity, err)
	}
}

func assertBest(t *testing.T, book *Book, side Side, want Quote, wantOK bool) {
	t.Helper()

	got, ok := book.Best(side)
	if ok != wantOK || got != want {
		t.Fatalf("Best(%v) = (%+v, %v), want (%+v, %v)", side, got, ok, want, wantOK)
	}
}
