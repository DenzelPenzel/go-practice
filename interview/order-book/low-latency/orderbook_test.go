package orderbook

import (
	"errors"
	"testing"
)

func TestNewRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "zero capacity", cfg: Config{MinPrice: 1, MaxPrice: 99}},
		{name: "reversed prices", cfg: Config{MinPrice: 99, MaxPrice: 1, Capacity: 8}},
		{name: "price range too large", cfg: Config{MinPrice: 0, MaxPrice: Price(MaxDensePriceLevels), Capacity: 8}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.cfg)
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("New(%+v) error = %v, want ErrInvalidConfig", tt.cfg, err)
			}
		})
	}
}

func TestSubmitMaintainsBestPrices(t *testing.T) {
	book := newTestBook(t, 8)

	submit(t, book, Order{ID: 1, Side: Buy, Price: 40, Quantity: 10})
	submit(t, book, Order{ID: 2, Side: Buy, Price: 42, Quantity: 5})
	submit(t, book, Order{ID: 3, Side: Sell, Price: 45, Quantity: 7})

	assertBest(t, book, Buy, 42, 5, true)
	assertBest(t, book, Sell, 45, 7, true)

	if got := book.Len(); got != 3 {
		t.Fatalf("Len() = %d, want 3", got)
	}
}

func TestSubmitMatchesPriceThenFIFO(t *testing.T) {
	book := newTestBook(t, 8)

	submit(t, book, Order{ID: 1, Side: Sell, Price: 60, Quantity: 3})
	submit(t, book, Order{ID: 2, Side: Sell, Price: 60, Quantity: 4})

	trades := submit(t, book, Order{ID: 3, Side: Buy, Price: 60, Quantity: 5})
	want := []Trade{
		{ID: 1, TakerOrderID: 3, MakerOrderID: 1, Price: 60, Quantity: 3},
		{ID: 2, TakerOrderID: 3, MakerOrderID: 2, Price: 60, Quantity: 2},
	}
	assertTrades(t, trades, want)

	resting, ok := book.Order(2)
	if !ok {
		t.Fatal("Order(2) not found")
	}
	if resting.Quantity != 2 {
		t.Fatalf("Order(2).Quantity = %d, want 2", resting.Quantity)
	}
	assertBest(t, book, Sell, 60, 2, true)
}

func TestSubmitSweepsPriceLevels(t *testing.T) {
	book := newTestBook(t, 8)

	submit(t, book, Order{ID: 1, Side: Sell, Price: 55, Quantity: 2})
	submit(t, book, Order{ID: 2, Side: Sell, Price: 53, Quantity: 3})
	submit(t, book, Order{ID: 3, Side: Sell, Price: 54, Quantity: 4})

	trades := submit(t, book, Order{ID: 4, Side: Buy, Price: 54, Quantity: 6})
	want := []Trade{
		{ID: 1, TakerOrderID: 4, MakerOrderID: 2, Price: 53, Quantity: 3},
		{ID: 2, TakerOrderID: 4, MakerOrderID: 3, Price: 54, Quantity: 3},
	}
	assertTrades(t, trades, want)
	assertBest(t, book, Sell, 54, 1, true)
}

func TestSubmitRestsTakerRemainder(t *testing.T) {
	book := newTestBook(t, 8)

	submit(t, book, Order{ID: 1, Side: Sell, Price: 60, Quantity: 2})
	trades := submit(t, book, Order{ID: 2, Side: Buy, Price: 65, Quantity: 5})

	assertTrades(t, trades, []Trade{
		{ID: 1, TakerOrderID: 2, MakerOrderID: 1, Price: 60, Quantity: 2},
	})
	assertBest(t, book, Buy, 65, 3, true)
	assertBest(t, book, Sell, 0, 0, false)
}

func TestCancelRemovesMiddleOrderWithoutBreakingFIFO(t *testing.T) {
	book := newTestBook(t, 8)

	submit(t, book, Order{ID: 1, Side: Sell, Price: 50, Quantity: 2})
	submit(t, book, Order{ID: 2, Side: Sell, Price: 50, Quantity: 2})
	submit(t, book, Order{ID: 3, Side: Sell, Price: 50, Quantity: 2})

	cancelled, err := book.Cancel(2)
	if err != nil {
		t.Fatalf("Cancel(2) error = %v", err)
	}
	if cancelled.ID != 2 || cancelled.Quantity != 2 {
		t.Fatalf("Cancel(2) = %+v, want order 2 with quantity 2", cancelled)
	}

	trades := submit(t, book, Order{ID: 4, Side: Buy, Price: 50, Quantity: 4})
	want := []Trade{
		{ID: 1, TakerOrderID: 4, MakerOrderID: 1, Price: 50, Quantity: 2},
		{ID: 2, TakerOrderID: 4, MakerOrderID: 3, Price: 50, Quantity: 2},
	}
	assertTrades(t, trades, want)

	if _, err := book.Cancel(2); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("second Cancel(2) error = %v, want ErrOrderNotFound", err)
	}
}

func TestSubmitRejectsInvalidOrdersWithoutMutatingBook(t *testing.T) {
	tests := []struct {
		name    string
		order   Order
		wantErr error
	}{
		{name: "zero id", order: Order{Side: Buy, Price: 50, Quantity: 1}, wantErr: ErrInvalidOrder},
		{name: "invalid side", order: Order{ID: 1, Side: Side(2), Price: 50, Quantity: 1}, wantErr: ErrInvalidOrder},
		{name: "price below range", order: Order{ID: 1, Side: Buy, Price: 0, Quantity: 1}, wantErr: ErrInvalidPrice},
		{name: "price above range", order: Order{ID: 1, Side: Buy, Price: 100, Quantity: 1}, wantErr: ErrInvalidPrice},
		{name: "zero quantity", order: Order{ID: 1, Side: Buy, Price: 50}, wantErr: ErrInvalidQuantity},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			book := newTestBook(t, 2)
			if _, err := book.Submit(tt.order, nil); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Submit(%+v) error = %v, want %v", tt.order, err, tt.wantErr)
			}
			if book.Len() != 0 {
				t.Fatalf("Len() = %d after rejected order, want 0", book.Len())
			}
		})
	}
}

func TestSubmitRejectsDuplicateActiveOrderID(t *testing.T) {
	book := newTestBook(t, 2)
	submit(t, book, Order{ID: 1, Side: Buy, Price: 50, Quantity: 1})

	_, err := book.Submit(Order{ID: 1, Side: Sell, Price: 60, Quantity: 1}, nil)
	if !errors.Is(err, ErrDuplicateOrder) {
		t.Fatalf("duplicate Submit error = %v, want ErrDuplicateOrder", err)
	}
	assertBest(t, book, Buy, 50, 1, true)
}

func TestCapacityRejectsOnlyOrdersThatCannotFreeASlot(t *testing.T) {
	book := newTestBook(t, 1)
	submit(t, book, Order{ID: 1, Side: Buy, Price: 50, Quantity: 2})

	if _, err := book.Submit(Order{ID: 2, Side: Buy, Price: 49, Quantity: 1}, nil); !errors.Is(err, ErrCapacity) {
		t.Fatalf("non-crossing Submit error = %v, want ErrCapacity", err)
	}
	assertBest(t, book, Buy, 50, 2, true)

	trades := submit(t, book, Order{ID: 3, Side: Sell, Price: 50, Quantity: 3})
	assertTrades(t, trades, []Trade{
		{ID: 1, TakerOrderID: 3, MakerOrderID: 1, Price: 50, Quantity: 2},
	})
	assertBest(t, book, Sell, 50, 1, true)
}

func TestCancelMakesSlabSlotReusable(t *testing.T) {
	book := newTestBook(t, 1)
	submit(t, book, Order{ID: 1, Side: Buy, Price: 50, Quantity: 1})

	if _, err := book.Cancel(1); err != nil {
		t.Fatalf("Cancel(1) error = %v", err)
	}
	submit(t, book, Order{ID: 2, Side: Sell, Price: 60, Quantity: 1})

	if _, ok := book.Order(2); !ok {
		t.Fatal("Order(2) not found after slab slot reuse")
	}
}

func newTestBook(t *testing.T, capacity uint32) *OrderBook {
	t.Helper()

	book, err := New(Config{MinPrice: 1, MaxPrice: 99, Capacity: capacity})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return book
}

func submit(t *testing.T, book *OrderBook, order Order) []Trade {
	t.Helper()

	trades, err := book.Submit(order, nil)
	if err != nil {
		t.Fatalf("Submit(%+v) error = %v", order, err)
	}
	return trades
}

func assertBest(t *testing.T, book *OrderBook, side Side, wantPrice Price, wantQuantity Quantity, wantOK bool) {
	t.Helper()

	price, quantity, ok := book.Best(side)
	if ok != wantOK || price != wantPrice || quantity != wantQuantity {
		t.Fatalf("Best(%v) = (%d, %d, %v), want (%d, %d, %v)", side, price, quantity, ok, wantPrice, wantQuantity, wantOK)
	}
}

func assertTrades(t *testing.T, got, want []Trade) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("trade count = %d, want %d: got %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("trade %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
