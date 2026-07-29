package mempool

import "testing"

func TestRemoveSingleTransaction(t *testing.T) {
	pool := NewMempool(1)
	tx := Transaction{
		ID:       "tx-1",
		Sender:   "alice",
		Nonce:    1,
		GasPrice: 10,
	}

	if err := pool.Add(tx); err != nil {
		t.Fatalf("Add() error = %v", err)
	}

	if removed := pool.Remove(tx.ID); !removed {
		t.Fatal("Remove() = false, want true")
	}

	if size := pool.Size(); size != 0 {
		t.Fatalf("Size() = %d, want 0", size)
	}
}

func TestAddToZeroCapacityMempool(t *testing.T) {
	pool := NewMempool(0)
	tx := Transaction{
		ID:       "tx-1",
		Sender:   "alice",
		Nonce:    1,
		GasPrice: 10,
	}

	if err := pool.Add(tx); err == nil {
		t.Fatal("Add() error = nil, want non-nil")
	}

	if size := pool.Size(); size != 0 {
		t.Fatalf("Size() = %d, want 0", size)
	}
}

func TestRemoveClearsHeapSlot(t *testing.T) {
	pool := NewMempool(2)
	transactions := []Transaction{
		{ID: "tx-1", Sender: "alice", Nonce: 1, GasPrice: 10},
		{ID: "tx-2", Sender: "bob", Nonce: 1, GasPrice: 20},
	}

	for _, tx := range transactions {
		if err := pool.Add(tx); err != nil {
			t.Fatalf("Add(%q) error = %v", tx.ID, err)
		}
	}

	if removed := pool.Remove("tx-2"); !removed {
		t.Fatal("Remove() = false, want true")
	}

	backing := pool.lowest[:cap(pool.lowest)]
	if backing[len(pool.lowest)] != nil {
		t.Fatal("removed heap slot still references a transaction")
	}
}
