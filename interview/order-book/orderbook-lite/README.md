# orderbook-lite

Short interview version of the low-latency price-time order book. It preserves
the public API and matching behavior while keeping the implementation focused
on the data structures worth explaining at a whiteboard.

| Structure | Stores | Purpose |
|---|---|---|
| `levels[side][priceIndex]` | Total quantity, FIFO head/tail and count | Direct access to one price level |
| `active[side]` | One bit per non-empty price | Finds the next best price 64 levels at a time |
| `nodes[nodeID]` | Individual order and intrusive previous/next links | FIFO matching and constant-time unlink |
| `orders[OrderID]` | `OrderID -> nodeID` | Constant-time cancel |
| `best[side]` | Cached best price | Avoids bitmap scans on the normal matching path |
| `freeHead` | Head of the free-node chain | Reuses preallocated nodes |

The matching path is:

```text
best opposite price
        ↓
levels[opposite][priceIndex]
        ↓
level.head
        ↓
nodes[head]
        ↓
oldest maker at the best price
```

The book is deliberately single-writer. Parallelism belongs between independent
market shards, not inside one price-time-priority book.

Run:

```bash
go test ./interview/order-book/orderbook-lite
go test -race ./interview/order-book/orderbook-lite
go test -bench=. -benchmem ./interview/order-book/orderbook-lite
```
