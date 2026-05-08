/*
Concurrent Transaction Processor

You are given a set of accounts, each with an ID and a balance. You will receive a list of transactions, each transferring an amount of money from one account to another.

Implement a Go function that processes these transactions concurrently, ensuring:
- No race conditions or inconsistent balances.
- No account can go below zero.
- If any transaction is invalid (e.g., insufficient funds, non-existent account, negative amount), stop processing and return an error.

The function should support cancellation through context.Context.

Example Input:

  accounts := map[string]*Account{
      "A": {ID: "A", Balance: 1000},
      "B": {ID: "B", Balance: 500},
  }

  txs := []Tx{
      {From: "A", To: "B", Amount: 200},
      {From: "B", To: "A", Amount: 100},
  }

Expected Result:
- Balances are updated correctly (A=900, B=600) and no race conditions occur under concurrent execution.
*/

package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

type Account struct {
	ID      string
	Balance int

	mu sync.Mutex
}

type Tx struct {
	From   string
	To     string
	Amount int
}

func applyTx(ctx context.Context, acc map[string]*Account, tx Tx) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if tx.Amount < 0 {
		return fmt.Errorf("negative, from=%s", tx.From)
	}

	from := acc[tx.From]
	to := acc[tx.To]

	if from == nil || to == nil {
		return errors.New("from || to is empty")
	}

	first, second := order(from, to)

	if first.ID == second.ID {
		return errors.New("from and to are the same")
	}

	first.mu.Lock()
	defer first.mu.Unlock()
	second.mu.Lock()
	defer second.mu.Unlock()

	// A -> B | | B -> A

	if first.Balance < tx.Amount {
		return errors.New("wrong balance")
	}

	first.Balance -= tx.Amount
	second.Balance += tx.Amount

	return nil
}

func order(a, b *Account) (*Account, *Account) {
	if a.ID <= b.ID {
		return a, b
	}
	return b, a
}

func processTx(ctx context.Context, acc map[string]*Account, tsx []Tx) error {
	workers := runtime.NumCPU()
	workCh := make(chan Tx, len(tsx))

	go func() {
		for _, t := range tsx {
			select {
			case <-ctx.Done():
				return
			case workCh <- t:
				//
			}
		}
		close(workCh)
	}()

	g, gctx := errgroup.WithContext(ctx)

	for i := 0; i < workers; i++ {
		g.Go(func() error {
			for {
				select {
				case <-gctx.Done():
					return gctx.Err()

				case t, ok := <-workCh:
					if !ok {
						return nil
					}
					if err := applyTx(gctx, acc, t); err != nil {
						return err
					}
					return nil
				}
			}
		})
	}

	return g.Wait()
}

func main() {
	fmt.Println("Starting...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	accounts := map[string]*Account{
		"A": {ID: "A", Balance: 1000},
		"B": {ID: "B", Balance: 500},
	}

	txs := []Tx{
		{From: "A", To: "B", Amount: 200},
		{From: "B", To: "A", Amount: 100},
	}

	err := processTx(ctx, accounts, txs)
	if err != nil {
		panic(err)
	}

	for k, v := range accounts {
		fmt.Println("Acc balance", k, v)
	}
}
