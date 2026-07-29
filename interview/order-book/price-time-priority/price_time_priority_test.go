package orderbook

import "testing"

func TestPriceTimePriorityChoosesBestPriceBeforeOldestOrder(t *testing.T) {
	book := newTestBook(t, 8)

	// Order 1 arrives first but has the worst executable ask price
	submit(t, book, Order{ID: 1, Side: Sell, Price: 60, Quantity: 2})

	// Orders 2 and 3 share a better price and therefore retain FIFO between themselves
	submit(t, book, Order{ID: 2, Side: Sell, Price: 59, Quantity: 2})
	submit(t, book, Order{ID: 3, Side: Sell, Price: 59, Quantity: 2})

	// Order 4 arrives last but has the best ask price and must execute first
	submit(t, book, Order{ID: 4, Side: Sell, Price: 58, Quantity: 2})

	trades := submit(t, book, Order{ID: 5, Side: Buy, Price: 60, Quantity: 7})
	want := []Trade{
		{ID: 1, TakerOrderID: 5, MakerOrderID: 4, Price: 58, Quantity: 2},
		{ID: 2, TakerOrderID: 5, MakerOrderID: 2, Price: 59, Quantity: 2},
		{ID: 3, TakerOrderID: 5, MakerOrderID: 3, Price: 59, Quantity: 2},
		{ID: 4, TakerOrderID: 5, MakerOrderID: 1, Price: 60, Quantity: 1},
	}
	assertTrades(t, trades, want)

	remaining, ok := book.Order(1)
	if !ok {
		t.Fatal("Order(1) not found")
	}
	if remaining.Quantity != 1 {
		t.Fatalf("Order(1).Quantity = %d, want 1", remaining.Quantity)
	}
}
