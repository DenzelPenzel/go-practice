package orderbook

import "testing"

func BenchmarkSubmitAndCancel(b *testing.B) {
	book, err := New(Config{MinPrice: 1, MaxPrice: 999, Capacity: 1})
	if err != nil {
		b.Fatal(err)
	}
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

func BenchmarkFullMatch(b *testing.B) {
	book, err := New(Config{MinPrice: 1, MaxPrice: 999, Capacity: 1})
	if err != nil {
		b.Fatal(err)
	}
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
