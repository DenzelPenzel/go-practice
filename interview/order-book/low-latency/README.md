# Low-latency prediction-market order book

This package implements one outcome book, such as the `YES` book for a binary prediction market. It deliberately keeps collateral reservation, sequencing, journaling, and settlement outside the matching data structure.

## Data layout

The book uses four bounded structures allocated by `New`:

1. A dense array of price levels because prediction prices have a small fixed tick range
2. A bitset that marks non-empty price levels
3. A slab of order nodes connected by integer indices
4. An `order ID -> node index` map for direct cancellation

Each price level is an intrusive FIFO queue:

```text
price level 600

head -> order 7 -> order 12 -> order 19 <- tail
```

No `container/list`, `Box`-style node, timestamp, lock, or wall-clock read is used in the matching loop. FIFO is the order in which the single writer accepted commands.

## Price-time priority

Price-time priority applies two rules in order:

1. Execute the economically best price first
2. At the same price, execute the oldest sequenced order first

For incoming `BUY @ 0.60`, suppose the asks arrived in this order:

```text
order 1: SELL @ 0.60  arrived first
order 2: SELL @ 0.59  arrived second
order 3: SELL @ 0.59  arrived third
order 4: SELL @ 0.58  arrived last
```

The execution order is:

```text
order 4 @ 0.58  best price
order 2 @ 0.59  earlier of the two orders at 0.59
order 3 @ 0.59
order 1 @ 0.60  worst executable price
```

The implementation does not compare client timestamps. `best[side]` provides price priority, while `priceLevel.head` and tail insertion provide time priority. The upstream sequencer defines the authoritative command order.

## Why dense ticks work here

A prediction price is bounded between zero and one unit of collateral. With a tick size of `0.001`, the valid integer representation might be `1..999`. That makes a dense ladder predictable and cache-friendly.

For markets with very wide or sparse price domains, a radix tree, sorted sparse levels, or another design may use less memory.

## Complexity

| Operation | Cost |
|---|---:|
| Best bid/ask | `O(1)` cached lookup |
| Append at an existing price | `O(1)` |
| Add a new dense price level | `O(1)` |
| Cancel by order ID | `O(1)` normally |
| Remove the best price level | Up to `O(price ticks / 64)` bitset scan |
| Match | `O(filled maker orders + depleted-level scans)` |
| Memory | `O(price ticks + order capacity)` |

Cancellation of the final order at the best price may scan the bitset to find the next best price.

## API example

```go
book, err := orderbook.New(orderbook.Config{
    MinPrice: 1,
    MaxPrice: 999,
    Capacity: 100_000,
})
if err != nil {
    return err
}

trades := make([]orderbook.Trade, 0, 16)
trades, err = book.Submit(orderbook.Order{
    ID:       42,
    Side:     orderbook.Buy,
    Price:    600,
    Quantity: 100,
}, trades[:0])
```

`Submit` appends executions to caller-owned storage. A correctly sized reusable slice avoids trade-output allocations. If the capacity is exhausted, appending to the slice follows normal Go growth rules and allocates.

## Invariants

- Higher bids and lower asks have price priority
- Orders at one price have FIFO priority
- Trades execute at the resting maker price
- Every active order appears in exactly one price-level queue and in the locator map
- Every slab slot is either active or on the free list
- Empty price levels have no active bit
- Aggregate level quantity equals the sum of resting quantities
- A rejected command does not mutate the book

## Single-writer contract

`OrderBook` is intentionally not concurrency-safe. A sequencer sends commands to one owner goroutine for a market partition. This avoids locks and makes cancel-versus-fill races resolve solely by sequence order.

Signature verification, networking, and persistence can run in parallel outside the core, but they must produce one deterministic command stream.

## Boundaries

This package does not implement:

- Account balances or collateral reservation
- Nonces and replay protection
- Complementary `YES + NO` complete-set minting
- Market, IOC, FOK, or post-only order policies
- Durable journal, snapshots, or state roots
- Oracle resolution and redemption

Those belong in the exchange state machine around the order-book data structure. In particular, an order should reach `Submit` only after the risk layer has reserved its worst-case collateral or outcome shares.

## Verification

```bash
go test ./interview/order-book/low-latency
go test -race ./interview/order-book/low-latency
go test -bench=. -benchmem ./interview/order-book/low-latency
```
