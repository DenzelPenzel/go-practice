package mempool

import (
	"container/heap"
	"errors"
)

// Transaction represents a blockchain transaction in the mempool
type Transaction struct {
	ID       string // Unique transaction identifier
	Sender   string // Address of the sender
	Nonce    uint64 // Transaction nonce (sequence number)
	GasPrice uint64 // Gas price in wei (higher = higher priority)
	Data     string // Transaction data/payload
}

type heapItem struct {
	tx    Transaction
	index int
}

type minHeap []*heapItem

func (h minHeap) Len() int {
	return len(h)
}

func (h minHeap) Less(i, j int) bool {
	if h[i].tx.GasPrice == h[j].tx.GasPrice {
		return h[i].tx.ID < h[j].tx.ID
	}
	return h[i].tx.GasPrice < h[j].tx.GasPrice
}

func (h minHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}

func (h *minHeap) Push(val any) {
	item := val.(*heapItem)
	item.index = len(*h)
	*h = append(*h, item)
}

func (h *minHeap) Pop() any {
	old := *h
	n := len(old) - 1
	item := old[n]
	old[n] = nil
	item.index = -1
	*h = old[:n]
	return item
}

type maxHeap []Transaction

func (h maxHeap) Len() int {
	return len(h)
}

func (h maxHeap) Less(i, j int) bool {
	if h[i].GasPrice == h[j].GasPrice {
		return h[i].ID < h[j].ID
	}
	return h[i].GasPrice > h[j].GasPrice
}

func (h maxHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
}

func (h *maxHeap) Push(val any) {
	*h = append(*h, val.(Transaction))
}

func (h *maxHeap) Pop() any {
	old := *h
	tx := old[len(old)-1]
	*h = old[:len(old)-1]
	return tx
}

type duplicateKey struct {
	sender string
	nonce  uint64
}

// Mempool manages pending transactions with priority ordering
type Mempool struct {
	maxSize     int
	lowest      minHeap
	byId        map[string]*heapItem       // transaction_id -> heapItem
	byConflicts map[duplicateKey]*heapItem // (sender, nonce)
}

// NewMempool creates a new mempool with the given maximum capacity
func NewMempool(maxSize int) *Mempool {
	if maxSize < 0 {
		maxSize = 0
	}

	m := &Mempool{
		maxSize:     maxSize,
		byId:        make(map[string]*heapItem),
		byConflicts: make(map[duplicateKey]*heapItem),
	}

	heap.Init(&m.lowest)

	return m
}

// Add adds a transaction to the mempool
func (m *Mempool) Add(tx Transaction) error {
	if m.maxSize == 0 {
		return errors.New("mempool capacity is zero")
	}

	if _, ok := m.byId[tx.ID]; ok {
		return errors.New("duplicate tx")
	}

	// handle conflict
	key := duplicateKey{sender: tx.Sender, nonce: tx.Nonce}

	if current, ok := m.byConflicts[key]; ok {
		if tx.GasPrice <= current.tx.GasPrice {
			return errors.New("Found conflict")
		}
		m.remove(current)
		m.insert(tx)
		return nil
	}

	if len(m.byId) == m.maxSize {
		x := m.lowest[0]
		if tx.GasPrice <= x.tx.GasPrice {
			return errors.New("Low gas price")
		}
		m.remove(x)
	}

	m.insert(tx)

	return nil
}

// GetTop returns up to n highest priority transactions
// Transactions should be ordered by gas price (highest first)
func (m *Mempool) GetTop(n int) []Transaction {
	if n <= 0 || len(m.byId) == 0 {
		return nil
	}

	if n > len(m.byId) {
		n = len(m.byId)
	}

	sortedItems := make(maxHeap, 0, len(m.byId))
	for _, x := range m.byId {
		sortedItems = append(sortedItems, x.tx)
	}

	heap.Init(&sortedItems)
	res := make([]Transaction, 0, n)

	for len(res) < n {
		res = append(res, heap.Pop(&sortedItems).(Transaction))
	}

	return res
}

// Remove removes a transaction from the mempool by ID
// Returns true if the transaction was found and removed
func (m *Mempool) Remove(txID string) bool {
	item, ok := m.byId[txID]
	if !ok {
		return false
	}
	m.remove(item)
	return true
}

// Size returns the current number of transactions in the mempool
func (m *Mempool) Size() int {
	return len(m.byId)
}

func (m *Mempool) insert(tx Transaction) {
	item := &heapItem{tx: tx}
	heap.Push(&m.lowest, item)
	m.byId[tx.ID] = item
	key := duplicateKey{sender: tx.Sender, nonce: tx.Nonce}
	m.byConflicts[key] = item
}

func (m *Mempool) remove(item *heapItem) {
	heap.Remove(&m.lowest, item.index)
	delete(m.byId, item.tx.ID)
	key := duplicateKey{sender: item.tx.Sender, nonce: item.tx.Nonce}
	delete(m.byConflicts, key)
}
