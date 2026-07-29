# Version 1: Bid/Ask L2 book

This version stores only aggregate market depth:

```text
BID                           ASK
price  quantity               price  quantity
  42       8   <- best bid      43       4   <- best ask
  40      10                    45       7
```

It answers:

- What is the best bid?
- What is the best ask?
- What is the total quantity at a price?
- Is the book crossed (`best bid >= best ask`)?

It deliberately does **not** store individual orders. Therefore it cannot know
which trader arrived first and does not implement FIFO or matching.

The hot operations are `Add`, `Remove`, `Best`, and `Depth`. Prices are integer
ticks, and a dense price ladder plus a bitset avoids hot-path allocation.

Run:

```bash
go test ./interview/order-book/bid-ask
go test -bench=. -benchmem ./interview/order-book/bid-ask
```
