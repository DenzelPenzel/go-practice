// Package bidask implements an aggregated L2 bid and ask book
package bidask

import (
	"errors"
	"math/bits"
)

const MaxDensePriceLevels uint32 = 1 << 20

var (
	ErrInvalidConfig     = errors.New("invalid bid-ask config")
	ErrInvalidSide       = errors.New("invalid side")
	ErrInvalidPrice      = errors.New("invalid price")
	ErrInvalidQuantity   = errors.New("invalid quantity")
	ErrQuantityOverflow  = errors.New("quantity overflow")
	ErrInsufficientDepth = errors.New("insufficient depth")
)

type (
	Price    uint32
	Quantity uint64
)

type Side uint8

const (
	Bid Side = iota
	Ask
)

type Config struct {
	MinPrice Price
	MaxPrice Price
}

type Quote struct {
	Price    Price
	Quantity Quantity
}

// Book stores aggregate quantity at each bid and ask price
//
// Book has no individual orders and therefore has no FIFO or matching policy
type Book struct {
	minPrice Price
	maxPrice Price
	levels   [2][]Quantity
	active   [2][]uint64
	best     [2]Price
	hasBest  [2]bool
}

func New(cfg Config) (*Book, error) {
	if cfg.MaxPrice < cfg.MinPrice {
		return nil, ErrInvalidConfig
	}
	levelCount := uint64(cfg.MaxPrice) - uint64(cfg.MinPrice) + 1
	if levelCount == 0 || levelCount > uint64(MaxDensePriceLevels) {
		return nil, ErrInvalidConfig
	}

	book := &Book{minPrice: cfg.MinPrice, maxPrice: cfg.MaxPrice}
	wordCount := (int(levelCount) + 63) / 64
	for side := range book.levels {
		book.levels[side] = make([]Quantity, int(levelCount))
		book.active[side] = make([]uint64, wordCount)
	}
	return book, nil
}

// Add increases aggregate depth at one bid or ask price
func (b *Book) Add(side Side, price Price, quantity Quantity) error {
	if err := b.validate(side, price, quantity); err != nil {
		return err
	}

	index := b.priceIndex(price)
	current := b.levels[side][index]
	if current > ^Quantity(0)-quantity {
		return ErrQuantityOverflow
	}
	if current == 0 {
		b.activate(side, price)
	}
	b.levels[side][index] = current + quantity
	return nil
}

// Remove decreases aggregate depth at one bid or ask price
func (b *Book) Remove(side Side, price Price, quantity Quantity) error {
	if err := b.validate(side, price, quantity); err != nil {
		return err
	}

	index := b.priceIndex(price)
	current := b.levels[side][index]
	if current < quantity {
		return ErrInsufficientDepth
	}

	remaining := current - quantity
	b.levels[side][index] = remaining
	if remaining == 0 {
		b.deactivate(side, price)
	}
	return nil
}

// Best returns the best aggregate quote for a side
func (b *Book) Best(side Side) (Quote, bool) {
	if !validSide(side) || !b.hasBest[side] {
		return Quote{}, false
	}
	price := b.best[side]
	return Quote{Price: price, Quantity: b.levels[side][b.priceIndex(price)]}, true
}

// Depth returns aggregate quantity at an exact price
func (b *Book) Depth(side Side, price Price) (Quantity, bool) {
	if !validSide(side) || price < b.minPrice || price > b.maxPrice {
		return 0, false
	}
	quantity := b.levels[side][b.priceIndex(price)]
	return quantity, quantity != 0
}

// Crossed reports whether the best bid is executable against the best ask
func (b *Book) Crossed() bool {
	return b.hasBest[Bid] && b.hasBest[Ask] && b.best[Bid] >= b.best[Ask]
}

func (b *Book) validate(side Side, price Price, quantity Quantity) error {
	if !validSide(side) {
		return ErrInvalidSide
	}
	if price < b.minPrice || price > b.maxPrice {
		return ErrInvalidPrice
	}
	if quantity == 0 {
		return ErrInvalidQuantity
	}
	return nil
}

func (b *Book) activate(side Side, price Price) {
	index := b.priceIndex(price)
	b.active[side][index>>6] |= uint64(1) << uint(index&63)
	if !b.hasBest[side] || better(side, price, b.best[side]) {
		b.best[side] = price
		b.hasBest[side] = true
	}
}

func (b *Book) deactivate(side Side, price Price) {
	index := b.priceIndex(price)
	b.active[side][index>>6] &^= uint64(1) << uint(index&63)
	if b.hasBest[side] && b.best[side] == price {
		b.recomputeBest(side, price)
	}
}

// recomputeBest finds the next best price after drained, the former best price,
// has just had its bit cleared
//
// The search runs in one direction only, because drained was the extreme active
// price of its side, and it starts at drained rather than at the edge of the
// ladder because the words beyond the old best are provably empty
func (b *Book) recomputeBest(side Side, drained Price) {
	words := b.active[side]
	start := b.priceIndex(drained) >> 6
	if side == Bid {
		for wordIndex := start; wordIndex >= 0; wordIndex-- {
			word := words[wordIndex]
			if word == 0 {
				continue
			}
			bitIndex := 63 - bits.LeadingZeros64(word)
			b.best[side] = b.minPrice + Price(wordIndex*64+bitIndex)
			b.hasBest[side] = true
			return
		}
	} else {
		for wordIndex := start; wordIndex < len(words); wordIndex++ {
			word := words[wordIndex]
			if word == 0 {
				continue
			}
			bitIndex := bits.TrailingZeros64(word)
			b.best[side] = b.minPrice + Price(wordIndex*64+bitIndex)
			b.hasBest[side] = true
			return
		}
	}

	b.best[side] = 0
	b.hasBest[side] = false
}

func (b *Book) priceIndex(price Price) int {
	return int(price - b.minPrice)
}

func validSide(side Side) bool {
	return side == Bid || side == Ask
}

func better(side Side, candidate, current Price) bool {
	if side == Bid {
		return candidate > current
	}
	return candidate < current
}
