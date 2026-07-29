package orderbook

import (
	"math/rand"
	"testing"
)

func TestRandomizedOperationsPreserveInternalInvariants(t *testing.T) {
	book := newTestBook(t, 256)
	rng := rand.New(rand.NewSource(1))
	trades := make([]Trade, 0, 32)
	nextID := OrderID(1)

	for operation := 0; operation < 10_000; operation++ {
		if book.Len() > 0 && rng.Intn(4) == 0 {
			for id := range book.orders {
				if _, err := book.Cancel(id); err != nil {
					t.Fatalf("operation %d: Cancel(%d) error = %v", operation, id, err)
				}
				break
			}
		} else {
			order := Order{
				ID:       nextID,
				Side:     Side(rng.Intn(2)),
				Price:    Price(rng.Intn(99) + 1),
				Quantity: Quantity(rng.Intn(100) + 1),
			}
			nextID++
			var err error
			trades, err = book.Submit(order, trades[:0])
			if err != nil && err != ErrCapacity {
				t.Fatalf("operation %d: Submit(%+v) error = %v", operation, order, err)
			}
		}

		assertInvariants(t, book)
	}
}

func TestMatchingHotPathDoesNotAllocateAfterInitialization(t *testing.T) {
	book := newTestBook(t, 1)
	trades := make([]Trade, 0, 1)

	allocations := testing.AllocsPerRun(1_000, func() {
		var err error
		trades, err = book.Submit(Order{ID: 1, Side: Sell, Price: 50, Quantity: 1}, trades[:0])
		if err != nil {
			panic(err)
		}
		trades, err = book.Submit(Order{ID: 2, Side: Buy, Price: 50, Quantity: 1}, trades[:0])
		if err != nil {
			panic(err)
		}
	})

	if allocations != 0 {
		t.Fatalf("matching cycle allocations = %.2f, want 0", allocations)
	}
}

func assertInvariants(t *testing.T, book *OrderBook) {
	t.Helper()

	activeNodes := make(map[nodeID]struct{}, book.Len())
	activeOrders := 0

	for side := Buy; side <= Sell; side++ {
		var expectedBest Price
		hasExpectedBest := false

		for levelIndex := range book.levels[side] {
			level := &book.levels[side][levelIndex]
			price := book.minPrice + Price(levelIndex)
			bitSet := book.active[side][levelIndex>>6]&(uint64(1)<<uint(levelIndex&63)) != 0

			if level.count == 0 {
				if level.head != 0 || level.tail != 0 || level.total != 0 || bitSet {
					t.Fatalf("empty %s level %d has state %+v or active bit %v", side, price, *level, bitSet)
				}
				continue
			}

			if !bitSet || level.head == 0 || level.tail == 0 {
				t.Fatalf("active %s level %d has state %+v and active bit %v", side, price, *level, bitSet)
			}
			if !hasExpectedBest || betterPrice(side, price, expectedBest) {
				expectedBest = price
				hasExpectedBest = true
			}

			var previous nodeID
			var total Quantity
			var count uint32
			for id := level.head; id != 0; id = book.nodes[id].next {
				if _, duplicate := activeNodes[id]; duplicate {
					t.Fatalf("node %d appears more than once", id)
				}
				activeNodes[id] = struct{}{}

				node := &book.nodes[id]
				if node.previous != previous || node.side != side || node.price != price || node.remaining == 0 {
					t.Fatalf("invalid node %d at %s level %d: %+v", id, side, price, *node)
				}
				if located := book.orders[node.id]; located != id {
					t.Fatalf("order locator for %d = %d, want %d", node.id, located, id)
				}

				previous = id
				total += node.remaining
				count++
				activeOrders++
			}

			if previous != level.tail || total != level.total || count != level.count {
				t.Fatalf("%s level %d aggregate mismatch: tail=%d/%d total=%d/%d count=%d/%d", side, price, previous, level.tail, total, level.total, count, level.count)
			}
		}

		if book.hasBest[side] != hasExpectedBest || hasExpectedBest && book.best[side] != expectedBest {
			t.Fatalf("best %s = (%d, %v), want (%d, %v)", side, book.best[side], book.hasBest[side], expectedBest, hasExpectedBest)
		}
	}

	if activeOrders != book.Len() || len(book.orders) != book.Len() {
		t.Fatalf("active orders = %d, locator size = %d, Len() = %d", activeOrders, len(book.orders), book.Len())
	}
	for orderID, id := range book.orders {
		if _, ok := activeNodes[id]; !ok {
			t.Fatalf("order locator %d points to inactive node %d", orderID, id)
		}
	}

	freeNodes := 0
	seenFree := make(map[nodeID]struct{}, len(book.nodes)-1-book.Len())
	for id := book.freeHead; id != 0; id = book.nodes[id].next {
		if _, active := activeNodes[id]; active {
			t.Fatalf("node %d is both active and free", id)
		}
		if _, duplicate := seenFree[id]; duplicate {
			t.Fatalf("free list contains cycle at node %d", id)
		}
		seenFree[id] = struct{}{}
		freeNodes++
	}

	if activeOrders+freeNodes != len(book.nodes)-1 {
		t.Fatalf("active nodes %d + free nodes %d != capacity %d", activeOrders, freeNodes, len(book.nodes)-1)
	}
}
