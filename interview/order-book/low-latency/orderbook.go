// Package orderbook implements a bounded single-writer limit order book
package orderbook

import (
	"errors"
	"fmt"
	"math/bits"
)

const (
	// MaxDensePriceLevels bounds memory allocated by the dense price ladder
	MaxDensePriceLevels uint32 = 1 << 20

	// MaxOrderCapacity bounds memory allocated by the order slab and locator map
	MaxOrderCapacity uint32 = 1 << 24
)

var (
	ErrInvalidConfig   = errors.New("invalid order book config")
	ErrInvalidOrder    = errors.New("invalid order")
	ErrInvalidPrice    = errors.New("invalid price")
	ErrInvalidQuantity = errors.New("invalid quantity")
	ErrDuplicateOrder  = errors.New("duplicate active order")
	ErrOrderNotFound   = errors.New("order not found")
	ErrCapacity        = errors.New("order book capacity reached")
)

type (
	Price    uint32
	Quantity uint64
	OrderID  uint64
	nodeID   uint32
)

// Side identifies the direction of an order
type Side uint8

// Buy and Sell double as array indices into the [2] side dimension of
// OrderBook, so these two constants must keep their values 0 and 1
//
// Reordering them silently swaps every bid with every ask
const (
	Buy Side = iota
	Sell
)

func (s Side) String() string {
	switch s {
	case Buy:
		return "buy"
	case Sell:
		return "sell"
	default:
		return fmt.Sprintf("side(%d)", s)
	}
}

// Config defines the bounded resources allocated by an OrderBook
type Config struct {
	MinPrice Price
	MaxPrice Price
	Capacity uint32
}

// Order is a funded limit order submitted to the matching core
type Order struct {
	ID       OrderID
	Quantity Quantity
	Price    Price
	Side     Side
}

// Trade is a deterministic execution against a resting maker order
type Trade struct {
	ID           uint64
	TakerOrderID OrderID
	MakerOrderID OrderID
	Quantity     Quantity
	Price        Price
}

type priceLevel struct {
	total Quantity
	head  nodeID
	tail  nodeID
	count uint32
}

type orderNode struct {
	id        OrderID
	remaining Quantity
	price     Price
	previous  nodeID
	next      nodeID
	side      Side
	_         [3]byte
}

// OrderBook stores one prediction-market outcome using a dense price ladder and an intrusive slab
//
// OrderBook is intentionally not safe for concurrent use
// because one writer preserves deterministic price-time priority
type OrderBook struct {
	minPrice Price
	maxPrice Price

	// The leading [2] on the four fields below is the side dimension, indexed
	// directly by a Side value, so active[side] is a slot pick rather than a
	// lookup and one code path can serve both sides
	//
	// Submit relies on that: it matches against oppositeSide(order.Side), a
	// value unknown at compile time, and named bids and asks fields would force
	// a branch at every such point
	//
	// nodes below is deliberately not split this way because resting orders of
	// both sides share one slab

	// levels is a dense price ladder addressed by priceIndex, so levels[Buy][7]
	// holds everything resting on the buy side at price minPrice+7
	//
	// An element is a priceLevel rather than a list of orders: it carries the
	// aggregate total plus the head and tail of that price's FIFO queue,
	// while the orders themselves live in nodes
	levels [2][]priceLevel

	// active answers "which prices hold anything" for one side, and it exists
	// because levels is almost entirely empty: orders rest on a handful of
	// prices while the ladder spans up to MaxDensePriceLevels of them
	//
	// Rather than walk 24 bytes of priceLevel per price to find the next best
	// one, active keeps a shrunken mirror of the same map at one bit per price,
	// which is 25.2MB versus 131KB at the 1<<20 ceiling and turns a
	// memory-bound scan into a cache-resident one, measured 57x faster
	//
	// Both sides cover the same price range rather than half of it each, so a
	// bid bit and an ask bit can be set at one price, which is a crossed book
	//
	// The whole structure rests on one invariant that activate and deactivate
	// must preserve, since the same fact is now stored twice:
	//
	//	bit i of active[side] is set  <=>  levels[side][i].count > 0
	//
	// New explains how the bits are packed into uint64 words
	active [2][]uint64

	// best caches the best price per side so the Submit hot path never scans for it
	best    [2]Price
	hasBest [2]bool

	nodes    []orderNode
	freeHead nodeID
	orders   map[OrderID]nodeID
	length   uint32

	nextTradeID uint64
}

// New allocates all dense price levels and order nodes up front
func New(cfg Config) (*OrderBook, error) {
	if cfg.Capacity == 0 || cfg.Capacity > MaxOrderCapacity || cfg.MaxPrice < cfg.MinPrice {
		return nil, ErrInvalidConfig
	}

	levelCount := uint64(cfg.MaxPrice) - uint64(cfg.MinPrice) + 1
	if levelCount == 0 || levelCount > uint64(MaxDensePriceLevels) {
		return nil, ErrInvalidConfig
	}

	book := &OrderBook{
		minPrice: cfg.MinPrice,
		maxPrice: cfg.MaxPrice,
		nodes:    make([]orderNode, int(cfg.Capacity)+1),
		freeHead: 1,
		orders:   make(map[OrderID]nodeID, int(cfg.Capacity)),
	}

	// Go has no bit-addressable slice type, so the active bits are packed 64 to
	// a uint64, which makes wordCount a count of words rather than of bits
	//
	// A word here is one uint64, that is 64 bits: exactly what fits in a 64-bit
	// CPU register, and exactly what LeadingZeros64 and TrailingZeros64 consume
	// in a single machine instruction inside recomputeBest
	//
	// wordCount is ceil(levelCount / 64), and the (n + 63) / 64 form is needed
	// because integer division in Go rounds down:
	//
	//	levelCount = 64   ->  (64 + 63) / 64  = 1 word,  all 64 bits in use
	//	levelCount = 65   ->  (65 + 63) / 64  = 2 words, 1 bit used in the second
	//	levelCount = 151  ->  (151 + 63) / 64 = 3 words, 23 bits used in the third
	//
	// Without the +63, levelCount = 65 would yield 65 / 64 = 1 word and the
	// level at index 64 would have no bit to live in
	//
	// Layout for Config{MinPrice: 100, MaxPrice: 250}, levelCount = 151:
	//
	//	levels[side]  151 priceLevel entries, index = price - minPrice
	//	active[side]  3 words = 192 bits, of which 151 are live and 41 stay zero
	//
	//	word 0  bits   0..63   prices 100..163
	//	word 1  bits  64..127  prices 164..227
	//	word 2  bits 128..150  prices 228..250, bits 151..191 are unused
	//
	// A bitmap instead of a []bool saves 8x the memory, but the real win is
	// letting recomputeBest skip empty prices 64 at a time
	wordCount := (int(levelCount) + 63) / 64
	for side := range book.levels {
		book.levels[side] = make([]priceLevel, int(levelCount))
		book.active[side] = make([]uint64, wordCount)
	}

	for id := nodeID(1); id <= nodeID(cfg.Capacity); id++ {
		if id < nodeID(cfg.Capacity) {
			book.nodes[id].next = id + 1
		}
	}

	return book, nil
}

// Submit matches an order and rests any unfilled quantity
//
// Trades are appended to dst so callers can reuse storage and avoid hot-path allocations
func (b *OrderBook) Submit(order Order, dst []Trade) ([]Trade, error) {
	if err := b.validateOrder(order); err != nil {
		return dst, err
	}
	if _, exists := b.orders[order.ID]; exists {
		return dst, ErrDuplicateOrder
	}

	level := &b.levels[order.Side][b.priceIndex(order.Price)]
	if level.total > ^Quantity(0)-order.Quantity {
		return dst, ErrInvalidQuantity
	}

	opposite := oppositeSide(order.Side)
	if b.freeHead == 0 && !b.canMatch(order, opposite) {
		return dst, ErrCapacity
	}

	remaining := order.Quantity
	for remaining > 0 && b.hasBest[opposite] {
		// Price priority selects the lowest ask for a buy or the highest bid for a sell
		makerPrice := b.best[opposite]
		if !pricesCross(order.Side, order.Price, makerPrice) {
			break
		}

		makerLevel := &b.levels[opposite][b.priceIndex(makerPrice)]
		// Time priority selects the oldest sequenced order at the best price
		makerID := makerLevel.head
		maker := &b.nodes[makerID]
		fill := minQuantity(remaining, maker.remaining)

		remaining -= fill
		maker.remaining -= fill
		makerLevel.total -= fill
		b.nextTradeID++
		dst = append(dst, Trade{
			ID:           b.nextTradeID,
			TakerOrderID: order.ID,
			MakerOrderID: maker.id,
			Quantity:     fill,
			Price:        maker.price,
		})

		if maker.remaining == 0 {
			b.unlink(makerID, makerLevel)
		}
	}

	if remaining == 0 {
		return dst, nil
	}

	order.Quantity = remaining
	if !b.rest(order) {
		return dst, ErrCapacity
	}

	return dst, nil
}

// Cancel removes an active order in constant time using the order locator
func (b *OrderBook) Cancel(id OrderID) (Order, error) {
	nodeID, ok := b.orders[id]
	if !ok {
		return Order{}, ErrOrderNotFound
	}

	node := &b.nodes[nodeID]
	order := Order{
		ID:       node.id,
		Quantity: node.remaining,
		Price:    node.price,
		Side:     node.side,
	}
	level := &b.levels[node.side][b.priceIndex(node.price)]
	level.total -= node.remaining
	b.unlink(nodeID, level)

	return order, nil
}

// Best returns the best price and aggregate quantity for a side
func (b *OrderBook) Best(side Side) (Price, Quantity, bool) {
	if !validSide(side) || !b.hasBest[side] {
		return 0, 0, false
	}

	price := b.best[side]
	level := &b.levels[side][b.priceIndex(price)]
	return price, level.total, true
}

// Order returns a copy of an active order
func (b *OrderBook) Order(id OrderID) (Order, bool) {
	nodeID, ok := b.orders[id]
	if !ok {
		return Order{}, false
	}

	node := &b.nodes[nodeID]
	return Order{
		ID:       node.id,
		Quantity: node.remaining,
		Price:    node.price,
		Side:     node.side,
	}, true
}

// Len returns the number of active resting orders
func (b *OrderBook) Len() int {
	return int(b.length)
}

func (b *OrderBook) validateOrder(order Order) error {
	if order.ID == 0 || !validSide(order.Side) {
		return ErrInvalidOrder
	}
	if order.Price < b.minPrice || order.Price > b.maxPrice {
		return ErrInvalidPrice
	}
	if order.Quantity == 0 {
		return ErrInvalidQuantity
	}
	return nil
}

func (b *OrderBook) canMatch(order Order, opposite Side) bool {
	return b.hasBest[opposite] && pricesCross(order.Side, order.Price, b.best[opposite])
}

func (b *OrderBook) rest(order Order) bool {
	nodeID := b.allocateNode()
	if nodeID == 0 {
		return false
	}

	levelIndex := b.priceIndex(order.Price)
	level := &b.levels[order.Side][levelIndex]
	wasEmpty := level.count == 0
	node := &b.nodes[nodeID]
	// Appending at the tail preserves sequencer order without reading a wall clock
	*node = orderNode{
		id:        order.ID,
		remaining: order.Quantity,
		price:     order.Price,
		previous:  level.tail,
		side:      order.Side,
	}

	if level.tail != 0 {
		b.nodes[level.tail].next = nodeID
	} else {
		level.head = nodeID
	}
	level.tail = nodeID
	level.total += order.Quantity
	level.count++
	b.orders[order.ID] = nodeID
	b.length++

	// The bit flips only on the empty to non-empty edge, so a price already
	// carrying orders costs nothing here
	if wasEmpty {
		b.activate(order.Side, order.Price)
	}
	return true
}

func (b *OrderBook) unlink(id nodeID, level *priceLevel) {
	node := &b.nodes[id]
	if node.previous != 0 {
		b.nodes[node.previous].next = node.next
	} else {
		level.head = node.next
	}
	if node.next != 0 {
		b.nodes[node.next].previous = node.previous
	} else {
		level.tail = node.previous
	}

	level.count--
	delete(b.orders, node.id)
	b.length--
	side := node.side
	price := node.price
	b.releaseNode(id)

	// Mirror of rest: the bit clears only once the last order at this price is
	// gone, which keeps the active invariant true
	if level.count == 0 {
		b.deactivate(side, price)
	}
}

func (b *OrderBook) allocateNode() nodeID {
	id := b.freeHead
	if id == 0 {
		return 0
	}
	b.freeHead = b.nodes[id].next
	b.nodes[id] = orderNode{}
	return id
}

func (b *OrderBook) releaseNode(id nodeID) {
	b.nodes[id] = orderNode{next: b.freeHead}
	b.freeHead = id
}

func (b *OrderBook) activate(side Side, price Price) {
	index := b.priceIndex(price)
	// index>>6 is index/64, the word number, and index&63 is index%64, the bit
	// number within that word: 64 is a power of two, so a shift and a mask
	// stand in for division and remainder
	//
	// Price 205 with minPrice 100 gives index 105, word 105>>6 = 1 and
	// bit 105&63 = 41, and indeed 64*1 + 41 = 105
	b.active[side][index>>6] |= uint64(1) << uint(index&63)
	if !b.hasBest[side] || betterPrice(side, price, b.best[side]) {
		b.best[side] = price
		b.hasBest[side] = true
	}
}

func (b *OrderBook) deactivate(side Side, price Price) {
	index := b.priceIndex(price)
	// &^= clears one bit and leaves the other 63 bits of the word untouched
	b.active[side][index>>6] &^= uint64(1) << uint(index&63)
	if b.hasBest[side] && b.best[side] == price {
		b.recomputeBest(side, price)
	}
}

// recomputeBest finds the next best price after drained, the former best price,
// has just had its bit cleared
//
// The search runs in one direction only, because drained was the extreme active
// price of its side: no bit above the old best bid can be set, and none below
// the old best ask, so the successor always lies strictly on the worse side
//
// This function is why the bitmap exists: a word == 0 test skips 64 empty
// prices in one comparison, and the wanted bit inside a non-empty word is found
// by a single CPU instruction rather than by looping over 64 bits
//
// Starting at drained rather than at the edge of the ladder skips the words
// that side's invariant already proves empty, which at the 1<<20 ceiling is up
// to 16383 of the 16384 words
func (b *OrderBook) recomputeBest(side Side, drained Price) {
	words := b.active[side]
	start := b.priceIndex(drained) >> 6
	if side == Buy {
		// The best bid is the highest price, so the words are walked backwards
		for wordIndex := start; wordIndex >= 0; wordIndex-- {
			word := words[wordIndex]
			if word == 0 {
				continue
			}
			// The highest set bit is the highest active price in this word
			bitIndex := 63 - bits.LeadingZeros64(word)
			b.best[side] = b.minPrice + Price(wordIndex*64+bitIndex)
			b.hasBest[side] = true
			return
		}
	} else {
		// The best ask is the lowest price, so the words are walked forwards
		for wordIndex := start; wordIndex < len(words); wordIndex++ {
			word := words[wordIndex]
			if word == 0 {
				continue
			}
			// The lowest set bit is the lowest active price in this word
			bitIndex := bits.TrailingZeros64(word)
			b.best[side] = b.minPrice + Price(wordIndex*64+bitIndex)
			b.hasBest[side] = true
			return
		}
	}

	b.best[side] = 0
	b.hasBest[side] = false
}

// priceIndex maps a price onto a ladder index by arithmetic rather than search,
// placing minPrice at index 0 and maxPrice at index levelCount-1
func (b *OrderBook) priceIndex(price Price) int {
	return int(price - b.minPrice)
}

func validSide(side Side) bool {
	return side == Buy || side == Sell
}

func oppositeSide(side Side) Side {
	if side == Buy {
		return Sell
	}
	return Buy
}

func pricesCross(takerSide Side, takerPrice, makerPrice Price) bool {
	if takerSide == Buy {
		return takerPrice >= makerPrice
	}
	return takerPrice <= makerPrice
}

func betterPrice(side Side, candidate, current Price) bool {
	if side == Buy {
		return candidate > current
	}
	return candidate < current
}

func minQuantity(left, right Quantity) Quantity {
	if left < right {
		return left
	}
	return right
}
