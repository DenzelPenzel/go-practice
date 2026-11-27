package main

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

type appliedEntry struct {
	eventID     string
	executionID string
	revision    int64
	effect
}

type resolution struct {
	EventID string
	Status  string
	Error   string
}

// Keep this predicate aligned with execution_ready_idx.
const readyExecution = `pending_revision IS NOT NULL
	AND (status = 'CANCELLED' OR pending_revision <= revision + 1)`

const claimExecutions = `
	SELECT execution_id, revision, status, order_id, side, qty, price_minor
	FROM execution_state
	WHERE ` + readyExecution + `
	ORDER BY execution_id
	LIMIT $1
	FOR UPDATE SKIP LOCKED
`

func drain(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var count atomic.Int64
	for {
		g, workerCtx := errgroup.WithContext(ctx)
		for range applyWorkers {
			g.Go(func() error {
				for {
					claimed, applied, err := applyBatch(workerCtx, pool)
					if err != nil {
						return err
					}
					count.Add(int64(applied))
					if claimed == 0 {
						return nil
					}
				}
			})
		}
		if err := g.Wait(); err != nil {
			return count.Load(), err
		}

		// An empty SKIP LOCKED batch can hide work held by another process.
		// Wait for a ready row here so a concurrent rollback can be picked up.
		var executionID string
		err := pool.QueryRow(ctx, `
			SELECT execution_id FROM execution_state WHERE `+readyExecution+`
			ORDER BY execution_id LIMIT 1 FOR UPDATE
		`).Scan(&executionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return count.Load(), nil
		}
		if err != nil {
			return count.Load(), err
		}
	}
}

func applyBatch(ctx context.Context, pool *pgxpool.Pool) (int, int, error) {
	var claimed, applied int
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, claimExecutions, applyBatchSize)
		if err != nil {
			return err
		}
		defer rows.Close()

		var executionIDs []string
		states := make(map[string]executionState)
		for rows.Next() {
			var executionID string
			var state executionState
			err := rows.Scan(&executionID, &state.Revision, &state.Status,
				&state.OrderID, &state.Side, &state.Qty, &state.Price)
			if err != nil {
				return err
			}
			executionIDs = append(executionIDs, executionID)
			states[executionID] = state
		}
		if err := rows.Err(); err != nil || len(executionIDs) == 0 {
			return err
		}

		results, entries, err := decideBatch(ctx, tx, executionIDs, states)
		if err != nil {
			return err
		}

		if len(entries) > 0 {
			_, err := tx.CopyFrom(ctx, pgx.Identifier{"ledger"}, []string{
				"execution_id", "revision", "event_id", "position_delta", "cash_delta_minor",
			}, pgx.CopyFromSlice(len(entries), func(i int) ([]any, error) {
				e := entries[i]
				return []any{e.executionID, e.revision, e.eventID, e.Position, e.Cash}, nil
			}))
			if err != nil {
				return fmt.Errorf("insert ledger: %w", err)
			}
		}
		if len(results) > 0 {
			ids := make([]string, len(results))
			statuses := make([]string, len(results))
			reasons := make([]string, len(results))
			for i, r := range results {
				ids[i], statuses[i], reasons[i] = r.EventID, r.Status, r.Error
			}
			tag, err := tx.Exec(ctx, `
				UPDATE inbox_events i
				SET status = u.status, error = NULLIF(u.error, '')
				FROM unnest($1::text[], $2::text[], $3::text[]) AS u(event_id, status, error)
				WHERE i.event_id = u.event_id AND i.status = 'PENDING'
			`, ids, statuses, reasons)
			if err != nil {
				return fmt.Errorf("mark inbox status: %w", err)
			}
			if tag.RowsAffected() != int64(len(results)) {
				return fmt.Errorf("inbox changed while applying batch")
			}
		}

		n := len(executionIDs)
		revisions := make([]int64, n)
		statuses := make([]string, n)
		orders := make([]string, n)
		sides := make([]string, n)
		qtys := make([]int64, n)
		prices := make([]int64, n)

		for i, executionID := range executionIDs {
			s := states[executionID]
			revisions[i] = s.Revision
			statuses[i] = s.Status
			orders[i] = s.OrderID
			sides[i] = s.Side
			qtys[i] = s.Qty
			if s.Price != nil {
				prices[i] = *s.Price
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE execution_state s
			SET revision = u.revision,
			    status = u.status,
			    order_id = u.order_id,
			    side = u.side,
			    qty = u.qty,
			    price_minor = NULLIF(u.price_minor, 0),
			    pending_revision = (
			        SELECT revision FROM inbox_events
			        WHERE execution_id = s.execution_id AND status = 'PENDING'
			        ORDER BY revision, event_id LIMIT 1
			    )
			FROM unnest($1::text[], $2::bigint[], $3::text[], $4::text[],
			            $5::text[], $6::bigint[], $7::bigint[])
			     AS u(execution_id, revision, status, order_id, side, qty, price_minor)
			WHERE s.execution_id = u.execution_id
		`, executionIDs, revisions, statuses, orders, sides, qtys, prices)
		if err != nil {
			return err
		}
		claimed, applied = len(executionIDs), len(entries)
		return nil
	})
	if err != nil {
		return 0, 0, fmt.Errorf("apply batch: %w", err)
	}
	return claimed, applied, nil
}

func decideBatch(
	ctx context.Context,
	tx pgx.Tx,
	executionIDs []string,
	states map[string]executionState,
) ([]resolution, []appliedEntry, error) {
	// Read the queue in a fresh snapshot with the execution rows locked.
	rows, err := tx.Query(ctx, `
		SELECT i.event_id, s.execution_id, i.revision, i.payload,
		       COALESCE((i.payload - 'event_id') = (original.payload - 'event_id'), false),
		       COALESCE(booked.position, 0)::bigint,
		       COALESCE(booked.cash, 0)::bigint
		FROM unnest($1::text[]) AS claimed(execution_id)
		JOIN execution_state s USING (execution_id)
		JOIN LATERAL (
		    SELECT event_id, revision, payload FROM inbox_events
		    WHERE execution_id = s.execution_id AND status = 'PENDING'
		    ORDER BY revision, event_id LIMIT 1
		) i ON true
		LEFT JOIN ledger l ON l.execution_id = s.execution_id AND l.revision = i.revision
		LEFT JOIN inbox_events original ON original.event_id = l.event_id
		LEFT JOIN LATERAL (
		    SELECT SUM(position_delta) AS position, SUM(cash_delta_minor) AS cash
		    FROM ledger
		    WHERE execution_id = s.execution_id AND i.revision = s.revision + 1
		      AND s.status <> 'CANCELLED'
		) booked ON true
	`, executionIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	results := make([]resolution, 0, len(executionIDs))
	entries := make([]appliedEntry, 0, len(executionIDs))
	for rows.Next() {
		var eventID, executionID string
		var revision int64
		var raw []byte
		var duplicate bool
		var booked effect
		if err := rows.Scan(&eventID, &executionID, &revision, &raw, &duplicate,
			&booked.Position, &booked.Cash); err != nil {
			return nil, nil, err
		}
		old := states[executionID]
		switch {
		case revision <= old.Revision:
			if duplicate {
				results = append(results, resolution{EventID: eventID, Status: "DUPLICATE"})
			} else {
				results = append(results, resolution{eventID, "CONFLICT", "different payload for an applied revision"})
			}
			continue
		case old.Status == "CANCELLED":
			results = append(results, resolution{eventID, "CONFLICT", "execution is cancelled"})
			continue
		case revision > old.Revision+1:
			continue
		}

		e, err := decodeEvent(raw)
		if err != nil {
			results = append(results, resolution{eventID, "CONFLICT", "invalid persisted event: " + err.Error()})
			continue
		}
		if e.EventID != eventID || e.ExecutionID != executionID || e.Revision != revision {
			results = append(results, resolution{eventID, "CONFLICT", "payload identity differs from inbox"})
			continue
		}

		next, delta, err := advance(old, e, booked)
		if err != nil {
			results = append(results, resolution{eventID, "CONFLICT", err.Error()})
			continue
		}
		states[executionID] = next
		entries = append(entries, appliedEntry{eventID, executionID, revision, delta})
		results = append(results, resolution{EventID: eventID, Status: "APPLIED"})
	}
	return results, entries, rows.Err()
}
