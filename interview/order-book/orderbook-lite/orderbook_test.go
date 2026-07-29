package orderbook

import (
	"errors"
	"testing"
)

func TestPriceTimePriority(t *testing.T) {
	book := testBook(t, 8)
	mustSubmit(t, book, Order{ID: 1, Side: Sell, Price: 60, Quantity: 2})
	mustSubmit(t, book, Order{ID: 2, Side: Sell, Price: 59, Quantity: 2})
	mustSubmit(t, book, Order{ID: 3, Side: Sell, Price: 59, Quantity: 2})
	mustSubmit(t, book, Order{ID: 4, Side: Sell, Price: 58, Quantity: 2})

	got := mustSubmit(t, book, Order{ID: 5, Side: Buy, Price: 60, Quantity: 7})
	want := []Trade{
		{ID: 1, TakerOrderID: 5, MakerOrderID: 4, Price: 58, Quantity: 2},
		{ID: 2, TakerOrderID: 5, MakerOrderID: 2, Price: 59, Quantity: 2},
		{ID: 3, TakerOrderID: 5, MakerOrderID: 3, Price: 59, Quantity: 2},
		{ID: 4, TakerOrderID: 5, MakerOrderID: 1, Price: 60, Quantity: 1},
	}
	assertTrades(t, got, want)
	assertBest(t, book, Sell, 60, 1, true)
}

func TestCancelMiddleKeepsFIFO(t *testing.T) {
	book := testBook(t, 4)
	for id := OrderID(1); id <= 3; id++ {
		mustSubmit(t, book, Order{ID: id, Side: Sell, Price: 50, Quantity: 1})
	}

	if _, err := book.Cancel(2); err != nil {
		t.Fatal(err)
	}
	got := mustSubmit(t, book, Order{ID: 4, Side: Buy, Price: 50, Quantity: 2})
	want := []Trade{
		{ID: 1, TakerOrderID: 4, MakerOrderID: 1, Price: 50, Quantity: 1},
		{ID: 2, TakerOrderID: 4, MakerOrderID: 3, Price: 50, Quantity: 1},
	}
	assertTrades(t, got, want)
}

func TestValidationAndCapacity(t *testing.T) {
	if _, err := New(Config{MinPrice: 1, MaxPrice: 99}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("New() error = %v, want ErrInvalidConfig", err)
	}

	book := testBook(t, 1)
	if _, err := book.Submit(Order{ID: 1, Side: Buy, Price: 0, Quantity: 1}, nil); !errors.Is(err, ErrInvalidPrice) {
		t.Fatalf("Submit() error = %v, want ErrInvalidPrice", err)
	}
	mustSubmit(t, book, Order{ID: 1, Side: Buy, Price: 50, Quantity: 1})
	if _, err := book.Submit(Order{ID: 2, Side: Buy, Price: 49, Quantity: 1}, nil); !errors.Is(err, ErrCapacity) {
		t.Fatalf("Submit() error = %v, want ErrCapacity", err)
	}
	if _, err := book.Submit(Order{ID: 1, Side: Sell, Price: 50, Quantity: 1}, nil); !errors.Is(err, ErrDuplicateOrder) {
		t.Fatalf("Submit() error = %v, want ErrDuplicateOrder", err)
	}
}

func TestMatchingCycleDoesNotAllocate(t *testing.T) {
	book := testBook(t, 1)
	trades := make([]Trade, 0, 1)
	allocations := testing.AllocsPerRun(1_000, func() {
		var err error
		trades, err = book.Submit(Order{ID: 1, Side: Sell, Price: 50, Quantity: 1}, trades[:0])
		if err != nil {
			panic(err)
		}
		trades, err = book.Submit(Order{ID: 2, Side: Buy, Price: 50, Quantity: 1}, trades[:0])
		if err != nil {
			panic(err)
		}
	})
	if allocations != 0 {
		t.Fatalf("allocations = %.2f, want 0", allocations)
	}
}

func testBook(t *testing.T, capacity uint32) *OrderBook {
	t.Helper()
	book, err := New(Config{MinPrice: 1, MaxPrice: 99, Capacity: capacity})
	if err != nil {
		t.Fatal(err)
	}
	return book
}

func mustSubmit(t *testing.T, book *OrderBook, order Order) []Trade {
	t.Helper()
	trades, err := book.Submit(order, nil)
	if err != nil {
		t.Fatal(err)
	}
	return trades
}

func assertBest(t *testing.T, book *OrderBook, side Side, price Price, quantity Quantity, ok bool) {
	t.Helper()
	gotPrice, gotQuantity, gotOK := book.Best(side)
	if gotPrice != price || gotQuantity != quantity || gotOK != ok {
		t.Fatalf("Best(%v) = (%d, %d, %v), want (%d, %d, %v)", side, gotPrice, gotQuantity, gotOK, price, quantity, ok)
	}
}

func assertTrades(t *testing.T, got, want []Trade) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d trades, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("trade %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
