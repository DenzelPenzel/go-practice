package orderbook

import "testing"

var (
	benchmarkPrice    Price
	benchmarkQuantity Quantity
	benchmarkOK       bool
)

func BenchmarkSubmitAndCancelRestingOrder(b *testing.B) {
	book := benchmarkBook(b, 1_000)
	order := Order{ID: 1, Side: Buy, Price: 500, Quantity: 10}
	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if _, err := book.Submit(order, nil); err != nil {
			b.Fatal(err)
		}
		if _, err := book.Cancel(order.ID); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSubmitFullMatch(b *testing.B) {
	book := benchmarkBook(b, 1)
	trades := make([]Trade, 0, 1)
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		makerID := OrderID(i*2 + 1)
		takerID := makerID + 1
		if _, err := book.Submit(Order{ID: makerID, Side: Sell, Price: 500, Quantity: 10}, nil); err != nil {
			b.Fatal(err)
		}
		if _, err := book.Submit(Order{ID: takerID, Side: Buy, Price: 500, Quantity: 10}, trades[:0]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSubmitSweepEightLevels(b *testing.B) {
	book := benchmarkBook(b, 8)
	trades := make([]Trade, 0, 8)
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		baseID := OrderID(i*9 + 1)
		for level := 0; level < 8; level++ {
			order := Order{
				ID:       baseID + OrderID(level),
				Side:     Sell,
				Price:    Price(500 + level),
				Quantity: 10,
			}
			if _, err := book.Submit(order, nil); err != nil {
				b.Fatal(err)
			}
		}

		taker := Order{ID: baseID + 8, Side: Buy, Price: 507, Quantity: 80}
		if _, err := book.Submit(taker, trades[:0]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBestPrice(b *testing.B) {
	book := benchmarkBook(b, 1)
	if _, err := book.Submit(Order{ID: 1, Side: Buy, Price: 500, Quantity: 10}, nil); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		benchmarkPrice, benchmarkQuantity, benchmarkOK = book.Best(Buy)
	}
}

func benchmarkBook(b *testing.B, capacity uint32) *OrderBook {
	b.Helper()

	book, err := New(Config{MinPrice: 1, MaxPrice: 999, Capacity: capacity})
	if err != nil {
		b.Fatal(err)
	}
	return book
}
