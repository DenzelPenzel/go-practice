package quotas

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

const maxQuotes = 5

type QuoteRequest struct {
	IntentID string
	TokenIn  string
	TokenOut string
	AmountIn int64
}

type Quote struct {
	SolverID  string
	AmountOut int64
	ExpiresAt time.Time
}

type Solver interface {
	RequestQuote(ctx context.Context, req QuoteRequest) (Quote, error)
}

type Relay struct {
	solvers []Solver
}

func NewRelay(solvers []Solver) *Relay {
	return &Relay{
		solvers: solvers,
	}
}

func (r *Relay) Quote(ctx context.Context, req QuoteRequest) ([]Quote, error) {
	if len(r.solvers) == 0 {
		return nil, nil
	}

	quoteCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	res := make(chan Quote, len(r.solvers))

	var wg sync.WaitGroup

	for _, solver := range r.solvers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			q, err := solver.RequestQuote(quoteCtx, req)
			if err != nil {
				return
			}

			if err := validateQuote(q, req); err != nil {
				return
			}

			select {
			case res <- q:
			case <-quoteCtx.Done():
			}
		}()
	}

	go func() {
		wg.Wait()
		close(res)
	}()

	quotes := make([]Quote, 0, len(r.solvers))

	for {
		select {
		case q, ok := <-res:
			if !ok {
				return topQuotes(quotes), nil
			}

			quotes = append(quotes, q)

		case <-quoteCtx.Done():
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("quote request canceled: %w", err)
			}

			return topQuotes(quotes), nil
		}
	}

}

func topQuotes(quotes []Quote) []Quote {
	sort.SliceStable(quotes, func(i, j int) bool {
		if quotes[i].AmountOut == quotes[j].AmountOut {
			return quotes[i].SolverID < quotes[j].SolverID
		}
		return quotes[i].AmountOut > quotes[j].AmountOut
	})

	if len(quotes) > maxQuotes {
		quotes = quotes[:maxQuotes]
	}

	return quotes
}

func validateQuote(q Quote, req QuoteRequest) error {
	if q.SolverID == "" {
		return errors.New("id is required")
	}

	if q.AmountOut <= 0 {
		return errors.New("amount out must be positive")
	}

	if time.Now().After(q.ExpiresAt) {
		return errors.New("quote is expired")
	}

	return nil
}

func main() {
	ctx := context.Background()

	relay := NewRelay([]Solver{
		MockSolver{ID: "solver-a", Delay: 200 * time.Millisecond, AmountOut: 980},
		MockSolver{ID: "solver-b", Delay: 100 * time.Millisecond, AmountOut: 1010},
		MockSolver{ID: "solver-c", Delay: 500 * time.Millisecond, AmountOut: 995},
		MockSolver{ID: "solver-d", Delay: 4 * time.Second, AmountOut: 1200},
		MockSolver{ID: "solver-e", Delay: 300 * time.Millisecond, AmountOut: -1},
		MockSolver{ID: "solver-f", Delay: 150 * time.Millisecond, Err: errors.New("upstream unavailable")},
		MockSolver{ID: "solver-g", Delay: 50 * time.Millisecond, Panic: true},
	})

	req := QuoteRequest{
		IntentID: "intent-123",
		TokenIn:  "NEAR",
		TokenOut: "USDC",
		AmountIn: 1_000_000,
	}

	quotes, err := relay.Quote(ctx, req)
	if err != nil {
		os.Exit(1)
	}

	fmt.Println("best quotes:")
	for i, quote := range quotes {
		fmt.Printf(
			"%d. solver=%s amount_out=%d expires_at=%s\n",
			i+1,
			quote.SolverID,
			quote.AmountOut,
			quote.ExpiresAt.Format(time.RFC3339),
		)
	}
}

type MockSolver struct {
	ID        string
	Delay     time.Duration
	AmountOut int64
	Err       error
	Panic     bool
}

func (m MockSolver) RequestQuote(ctx context.Context, req QuoteRequest) (Quote, error) {
	select {
	case <-time.After(m.Delay):
	case <-ctx.Done():
		return Quote{}, ctx.Err()
	}

	if m.Err != nil {
		return Quote{}, m.Err
	}

	return Quote{
		SolverID:  m.ID,
		AmountOut: m.AmountOut,
		ExpiresAt: time.Now().Add(30 * time.Second),
	}, nil
}
