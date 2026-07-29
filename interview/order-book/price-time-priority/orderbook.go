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
// OrderBook is intentionally not safe for concurrent use because one writer preserves deterministic price-time priority
type OrderBook struct {
	minPrice Price
	maxPrice Price

	levels  [2][]priceLevel
	active  [2][]uint64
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
	b.active[side][index>>6] |= uint64(1) << uint(index&63)
	if !b.hasBest[side] || betterPrice(side, price, b.best[side]) {
		b.best[side] = price
		b.hasBest[side] = true
	}
}

func (b *OrderBook) deactivate(side Side, price Price) {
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
func (b *OrderBook) recomputeBest(side Side, drained Price) {
	words := b.active[side]
	start := b.priceIndex(drained) >> 6
	if side == Buy {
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
