// Package orderbook implements a compact single-writer price-time order book
package orderbook

import (
	"errors"
	"fmt"
	"math/bits"
)

const (
	MaxDensePriceLevels uint32 = 1 << 20
	MaxOrderCapacity    uint32 = 1 << 24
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
	Side     uint8
)

const (
	Buy Side = iota
	Sell
)

func (s Side) String() string {
	if s == Buy {
		return "buy"
	}
	if s == Sell {
		return "sell"
	}
	return fmt.Sprintf("side(%d)", s)
}

type Config struct {
	MinPrice Price
	MaxPrice Price
	Capacity uint32
}

type Order struct {
	ID       OrderID
	Quantity Quantity
	Price    Price
	Side     Side
}

type Trade struct {
	ID           uint64
	TakerOrderID OrderID
	MakerOrderID OrderID
	Quantity     Quantity
	Price        Price
}

// priceLevel stores aggregate depth and the boundaries of one FIFO queue
type priceLevel struct {
	total Quantity
	head  nodeID
	tail  nodeID
	count uint32
}

// orderNode stores one order and its intrusive links inside a price level
type orderNode struct {
	id        OrderID
	remaining Quantity
	price     Price
	previous  nodeID
	next      nodeID
	side      Side
	_         [3]byte
}

// OrderBook combines a dense ladder, active-price bitmap and order-node slab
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

func New(cfg Config) (*OrderBook, error) {
	if cfg.Capacity == 0 || cfg.Capacity > MaxOrderCapacity || cfg.MaxPrice < cfg.MinPrice {
		return nil, ErrInvalidConfig
	}
	levelCount := uint64(cfg.MaxPrice) - uint64(cfg.MinPrice) + 1
	if levelCount == 0 || levelCount > uint64(MaxDensePriceLevels) {
		return nil, ErrInvalidConfig
	}

	b := &OrderBook{
		minPrice: cfg.MinPrice,
		maxPrice: cfg.MaxPrice,
		nodes:    make([]orderNode, int(cfg.Capacity)+1),
		freeHead: 1,
		orders:   make(map[OrderID]nodeID, int(cfg.Capacity)),
	}
	wordCount := (int(levelCount) + 63) / 64
	for side := range b.levels {
		b.levels[side] = make([]priceLevel, int(levelCount))
		b.active[side] = make([]uint64, wordCount)
	}
	for id := nodeID(1); id < nodeID(cfg.Capacity); id++ {
		b.nodes[id].next = id + 1
	}
	return b, nil
}

// Submit matches at the best price and then FIFO before resting any remainder
func (b *OrderBook) Submit(order Order, dst []Trade) ([]Trade, error) {
	if err := b.validate(order); err != nil {
		return dst, err
	}
	if _, exists := b.orders[order.ID]; exists {
		return dst, ErrDuplicateOrder
	}
	level := &b.levels[order.Side][b.priceIndex(order.Price)]
	if level.total > ^Quantity(0)-order.Quantity {
		return dst, ErrInvalidQuantity
	}

	opposite := other(order.Side)
	if b.freeHead == 0 && (!b.hasBest[opposite] || !crosses(order.Side, order.Price, b.best[opposite])) {
		return dst, ErrCapacity
	}

	remaining := order.Quantity
	for remaining > 0 && b.hasBest[opposite] {
		makerPrice := b.best[opposite]
		if !crosses(order.Side, order.Price, makerPrice) {
			break
		}

		makerLevel := &b.levels[opposite][b.priceIndex(makerPrice)]
		makerID := makerLevel.head
		maker := &b.nodes[makerID]
		fill := remaining
		if maker.remaining < fill {
			fill = maker.remaining
		}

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

func (b *OrderBook) Cancel(id OrderID) (Order, error) {
	nodeID, ok := b.orders[id]
	if !ok {
		return Order{}, ErrOrderNotFound
	}
	node := &b.nodes[nodeID]
	order := Order{ID: node.id, Quantity: node.remaining, Price: node.price, Side: node.side}
	level := &b.levels[node.side][b.priceIndex(node.price)]
	level.total -= node.remaining
	b.unlink(nodeID, level)
	return order, nil
}

func (b *OrderBook) Best(side Side) (Price, Quantity, bool) {
	if !validSide(side) || !b.hasBest[side] {
		return 0, 0, false
	}
	price := b.best[side]
	return price, b.levels[side][b.priceIndex(price)].total, true
}

func (b *OrderBook) Order(id OrderID) (Order, bool) {
	nodeID, ok := b.orders[id]
	if !ok {
		return Order{}, false
	}
	node := &b.nodes[nodeID]
	return Order{ID: node.id, Quantity: node.remaining, Price: node.price, Side: node.side}, true
}

func (b *OrderBook) Len() int {
	return int(b.length)
}

func (b *OrderBook) validate(order Order) error {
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

func (b *OrderBook) rest(order Order) bool {
	id := b.allocate()
	if id == 0 {
		return false
	}
	level := &b.levels[order.Side][b.priceIndex(order.Price)]
	wasEmpty := level.count == 0
	b.nodes[id] = orderNode{
		id:        order.ID,
		remaining: order.Quantity,
		price:     order.Price,
		previous:  level.tail,
		side:      order.Side,
	}
	if level.tail == 0 {
		level.head = id
	} else {
		b.nodes[level.tail].next = id
	}
	level.tail = id
	level.total += order.Quantity
	level.count++
	b.orders[order.ID] = id
	b.length++
	if wasEmpty {
		b.setActive(order.Side, order.Price)
	}
	return true
}

func (b *OrderBook) unlink(id nodeID, level *priceLevel) {
	node := &b.nodes[id]
	if node.previous == 0 {
		level.head = node.next
	} else {
		b.nodes[node.previous].next = node.next
	}
	if node.next == 0 {
		level.tail = node.previous
	} else {
		b.nodes[node.next].previous = node.previous
	}

	level.count--
	delete(b.orders, node.id)
	b.length--
	side, price := node.side, node.price
	b.release(id)
	if level.count == 0 {
		b.clearActive(side, price)
	}
}

func (b *OrderBook) allocate() nodeID {
	id := b.freeHead
	if id != 0 {
		b.freeHead = b.nodes[id].next
		b.nodes[id] = orderNode{}
	}
	return id
}

func (b *OrderBook) release(id nodeID) {
	b.nodes[id] = orderNode{next: b.freeHead}
	b.freeHead = id
}

func (b *OrderBook) setActive(side Side, price Price) {
	index := b.priceIndex(price)
	b.active[side][index>>6] |= uint64(1) << uint(index&63)
	if !b.hasBest[side] || betterPrice(side, price, b.best[side]) {
		b.best[side], b.hasBest[side] = price, true
	}
}

func (b *OrderBook) clearActive(side Side, price Price) {
	index := b.priceIndex(price)
	b.active[side][index>>6] &^= uint64(1) << uint(index&63)
	if b.hasBest[side] && b.best[side] == price {
		b.findNextBest(side, index>>6)
	}
}

func (b *OrderBook) findNextBest(side Side, start int) {
	if side == Buy {
		for wordIndex := start; wordIndex >= 0; wordIndex-- {
			word := b.active[side][wordIndex]
			if word != 0 {
				bitIndex := 63 - bits.LeadingZeros64(word)
				b.best[side] = b.minPrice + Price(wordIndex*64+bitIndex)
				b.hasBest[side] = true
				return
			}
		}
	} else {
		for wordIndex := start; wordIndex < len(b.active[side]); wordIndex++ {
			word := b.active[side][wordIndex]
			if word != 0 {
				bitIndex := bits.TrailingZeros64(word)
				b.best[side] = b.minPrice + Price(wordIndex*64+bitIndex)
				b.hasBest[side] = true
				return
			}
		}
	}
	b.best[side], b.hasBest[side] = 0, false
}

func (b *OrderBook) priceIndex(price Price) int {
	return int(price - b.minPrice)
}

func validSide(side Side) bool {
	return side == Buy || side == Sell
}

func other(side Side) Side {
	if side == Buy {
		return Sell
	}
	return Buy
}

func crosses(side Side, taker, maker Price) bool {
	if side == Buy {
		return taker >= maker
	}
	return taker <= maker
}

func betterPrice(side Side, candidate, current Price) bool {
	if side == Buy {
		return candidate > current
	}
	return candidate < current
}
