# Version 2: Price-time priority L3 matcher

This version stores every order and executes a taker using two rules in order:

1. **Price priority:** a buy takes the lowest ask; a sell takes the highest bid.
2. **Time priority:** at the same price, the oldest resting order executes first.

Example:

```text
Arrival order:  #1 ASK 60, #2 ASK 59, #3 ASK 59, #4 ASK 58
Incoming:       #5 BID 60 for quantity 7
Execution:      #4 -> #2 -> #3 -> #1
Reason:         best price first, then FIFO inside price 59
```

The implementation uses:

- a dense price ladder and active-level bitsets for best-price lookup;
- one intrusive doubly linked FIFO queue per price level;
- a preallocated slab for stable order nodes;
- an `OrderID -> nodeID` map for constant-time cancellation;
- a single-writer model for deterministic sequencing.

The two important lines are in `Submit` and `rest`:

- `makerPrice := b.best[opposite]` selects the best price;
- `makerID := makerLevel.head` selects the oldest order at that price;
- appending a new resting order to `level.tail` preserves FIFO.

Run:

```bash
go test ./interview/order-book/price-time-priority
go test -bench=. -benchmem ./interview/order-book/price-time-priority
```
