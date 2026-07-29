package orderbook

import (
	"math/bits"
	"math/rand"
	"testing"
)

// scanFromLadderEdge is the unbounded version of recomputeBest, kept only as a
// test oracle: it ignores the old best and walks the whole ladder
func scanFromLadderEdge(b *OrderBook, side Side) (Price, bool) {
	words := b.active[side]
	if side == Buy {
		for wordIndex := len(words) - 1; wordIndex >= 0; wordIndex-- {
			if words[wordIndex] == 0 {
				continue
			}
			bitIndex := 63 - bits.LeadingZeros64(words[wordIndex])
			return b.minPrice + Price(wordIndex*64+bitIndex), true
		}
		return 0, false
	}
	for wordIndex, word := range words {
		if word == 0 {
			continue
		}
		return b.minPrice + Price(wordIndex*64+bits.TrailingZeros64(word)), true
	}
	return 0, false
}

// TestRecomputeBestMatchesFullScan pins the bound added to recomputeBest: the
// search may start at the drained price instead of the ladder edge only if it
// still agrees with a full scan after every possible drain
func TestRecomputeBestMatchesFullScan(t *testing.T) {
	const (
		minPrice = Price(1000)
		maxPrice = Price(1400)
	)

	for _, side := range []Side{Buy, Sell} {
		t.Run(side.String(), func(t *testing.T) {
			random := rand.New(rand.NewSource(1))
			for range 200 {
				book, err := New(Config{MinPrice: minPrice, MaxPrice: maxPrice, Capacity: 64})
				if err != nil {
					t.Fatal(err)
				}

				// Rest orders on a random scatter of prices, some sharing a word
				// boundary and some far apart
				var nextID OrderID
				for range 1 + random.Intn(12) {
					nextID++
					price := minPrice + Price(random.Intn(int(maxPrice-minPrice)+1))
					if _, err := book.Submit(Order{
						ID:       nextID,
						Side:     side,
						Price:    price,
						Quantity: 1,
					}, nil); err != nil {
						t.Fatalf("submit at %d: %v", price, err)
					}
				}

				// Drain the book one best price at a time, checking after every
				// cancel that the bounded search still names the full-scan answer
				for book.hasBest[side] {
					price, _, ok := book.Best(side)
					if !ok {
						t.Fatal("hasBest disagrees with Best")
					}
					level := &book.levels[side][book.priceIndex(price)]
					for level.count > 0 {
						if _, err := book.Cancel(book.nodes[level.head].id); err != nil {
							t.Fatal(err)
						}
					}

					want, wantOK := scanFromLadderEdge(book, side)
					if wantOK != book.hasBest[side] {
						t.Fatalf("after draining %d: hasBest = %v, full scan found = %v",
							price, book.hasBest[side], wantOK)
					}
					if wantOK && want != book.best[side] {
						t.Fatalf("after draining %d: recomputeBest = %d, full scan = %d",
							price, book.best[side], want)
					}
				}

				if book.Len() != 0 {
					t.Fatalf("book not drained, %d orders left", book.Len())
				}
			}
		})
	}
}

// TestRecomputeBestSpansWords drains a bid whose successor sits several words
// below, so the word skipping loop runs rather than resolving inside one word
func TestRecomputeBestSpansWords(t *testing.T) {
	book, err := New(Config{MinPrice: 0, MaxPrice: 511, Capacity: 8})
	if err != nil {
		t.Fatal(err)
	}

	// Prices 5 and 300 land in words 0 and 4, leaving words 1 to 3 empty
	for i, price := range []Price{5, 300} {
		if _, err := book.Submit(Order{
			ID:       OrderID(i + 1),
			Side:     Buy,
			Price:    price,
			Quantity: 1,
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if book.best[Buy] != 300 {
		t.Fatalf("best bid = %d, want 300", book.best[Buy])
	}

	if _, err := book.Cancel(2); err != nil {
		t.Fatal(err)
	}
	if !book.hasBest[Buy] || book.best[Buy] != 5 {
		t.Fatalf("best bid = %d (hasBest %v), want 5", book.best[Buy], book.hasBest[Buy])
	}

	if _, err := book.Cancel(1); err != nil {
		t.Fatal(err)
	}
	if book.hasBest[Buy] {
		t.Fatalf("best bid = %d, want none", book.best[Buy])
	}
}
