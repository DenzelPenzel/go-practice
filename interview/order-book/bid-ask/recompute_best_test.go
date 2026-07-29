package bidask

import (
	"math/bits"
	"math/rand"
	"testing"
)

func sideName(side Side) string {
	if side == Bid {
		return "bid"
	}
	return "ask"
}

// scanFromLadderEdge is the unbounded version of recomputeBest, kept only as a
// test oracle: it ignores the old best and walks the whole ladder
func scanFromLadderEdge(b *Book, side Side) (Price, bool) {
	words := b.active[side]
	if side == Bid {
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

	for _, side := range []Side{Bid, Ask} {
		t.Run(sideName(side), func(t *testing.T) {
			random := rand.New(rand.NewSource(1))
			for range 200 {
				book, err := New(Config{MinPrice: minPrice, MaxPrice: maxPrice})
				if err != nil {
					t.Fatal(err)
				}

				// Aggregate depth onto a random scatter of prices, some sharing a
				// word boundary and some far apart
				for range 1 + random.Intn(12) {
					price := minPrice + Price(random.Intn(int(maxPrice-minPrice)+1))
					if err := book.Add(side, price, Quantity(1+random.Intn(5))); err != nil {
						t.Fatalf("add at %d: %v", price, err)
					}
				}

				// Drain the book one best price at a time, checking after every
				// removal that the bounded search still names the full-scan answer
				for book.hasBest[side] {
					quote, ok := book.Best(side)
					if !ok {
						t.Fatal("hasBest disagrees with Best")
					}
					if err := book.Remove(side, quote.Price, quote.Quantity); err != nil {
						t.Fatal(err)
					}

					want, wantOK := scanFromLadderEdge(book, side)
					if wantOK != book.hasBest[side] {
						t.Fatalf("after draining %d: hasBest = %v, full scan found = %v",
							quote.Price, book.hasBest[side], wantOK)
					}
					if wantOK && want != book.best[side] {
						t.Fatalf("after draining %d: recomputeBest = %d, full scan = %d",
							quote.Price, book.best[side], want)
					}
				}
			}
		})
	}
}

// TestRecomputeBestSpansWords drains a bid whose successor sits several words
// below, so the word skipping loop runs rather than resolving inside one word
func TestRecomputeBestSpansWords(t *testing.T) {
	book, err := New(Config{MinPrice: 0, MaxPrice: 511})
	if err != nil {
		t.Fatal(err)
	}

	// Prices 5 and 300 land in words 0 and 4, leaving words 1 to 3 empty
	for _, price := range []Price{5, 300} {
		if err := book.Add(Bid, price, 1); err != nil {
			t.Fatal(err)
		}
	}
	if book.best[Bid] != 300 {
		t.Fatalf("best bid = %d, want 300", book.best[Bid])
	}

	if err := book.Remove(Bid, 300, 1); err != nil {
		t.Fatal(err)
	}
	if !book.hasBest[Bid] || book.best[Bid] != 5 {
		t.Fatalf("best bid = %d (hasBest %v), want 5", book.best[Bid], book.hasBest[Bid])
	}

	if err := book.Remove(Bid, 5, 1); err != nil {
		t.Fatal(err)
	}
	if book.hasBest[Bid] {
		t.Fatalf("best bid = %d, want none", book.best[Bid])
	}
}
