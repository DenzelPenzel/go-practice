package bidask

import "testing"

var (
	benchmarkQuote Quote
	benchmarkOK    bool
)

func BenchmarkAddAndRemoveLevel(b *testing.B) {
	book := benchmarkBook(b)
	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if err := book.Add(Bid, 500, 10); err != nil {
			b.Fatal(err)
		}
		if err := book.Remove(Bid, 500, 10); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBestQuote(b *testing.B) {
	book := benchmarkBook(b)
	if err := book.Add(Ask, 500, 10); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		benchmarkQuote, benchmarkOK = book.Best(Ask)
	}
}

func benchmarkBook(b *testing.B) *Book {
	b.Helper()

	book, err := New(Config{MinPrice: 1, MaxPrice: 999})
	if err != nil {
		b.Fatal(err)
	}
	return book
}
