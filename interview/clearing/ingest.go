package main

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

type stagedEvent struct {
	event
	raw []byte
}

type loadStats struct {
	Rows  int64
	Added int64
}

func loadFile(ctx context.Context, pool *pgxpool.Pool, path string, parsers, writers, batchSize int) (loadStats, error) {
	var readCount, addedCount atomic.Int64
	err := withMmap(path, func(data []byte) error {
		g, ctx := errgroup.WithContext(ctx)
		batches := make(chan []stagedEvent, writers)

		var parsing sync.WaitGroup
		spans := splitFile(data, parsers)

		for _, s := range spans {
			parsing.Add(1)
			g.Go(func() error {
				defer parsing.Done()
				return parseBatches(ctx, data[s.start:s.end], s.start, batchSize, batches)
			})
		}

		g.Go(func() error {
			parsing.Wait()
			close(batches)
			return nil
		})

		for range writers {
			g.Go(func() error {
				for batch := range batches {
					n, err := loadBatch(ctx, pool, batch)
					if err != nil {
						return err
					}
					readCount.Add(int64(len(batch)))
					addedCount.Add(n)
				}
				return nil
			})
		}

		// Loaders read mmap-backed slices. Wait for them before unmapping.
		return g.Wait()
	})

	return loadStats{
		Rows:  readCount.Load(),
		Added: addedCount.Load(),
	}, err
}

func parseBatches(ctx context.Context, data []byte, offset, batchSize int, out chan<- []stagedEvent) error {
	batch := make([]stagedEvent, 0, batchSize)
	send := func() error {
		if len(batch) == 0 {
			return nil
		}
		select {
		case out <- batch:
			batch = make([]stagedEvent, 0, batchSize)
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	err := walkLines(data, offset, func(raw []byte, at int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		e, err := decodeEvent(raw)
		if err != nil {
			return fmt.Errorf("input at byte %d: %w", at, err)
		}
		batch = append(batch, stagedEvent{event: e, raw: raw})
		if len(batch) == batchSize {
			return send()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return send()
}

func loadBatch(ctx context.Context, pool *pgxpool.Pool, batch []stagedEvent) (int64, error) {
	eventIDs := make([]string, len(batch))
	executionIDs := make([]string, len(batch))
	revisions := make([]int64, len(batch))
	payloads := make([]string, len(batch))
	for i, e := range batch {
		eventIDs[i] = e.EventID
		executionIDs[i] = e.ExecutionID
		revisions[i] = e.Revision
		payloads[i] = string(e.raw)
	}

	var inserted int64
	// Both INSERTs order keys consistently across loaders.
	err := pool.QueryRow(ctx, `
		WITH inserted AS (
		    INSERT INTO inbox_events (event_id, execution_id, revision, payload)
		    SELECT event_id, execution_id, revision, payload::jsonb
		    FROM unnest($1::text[], $2::text[], $3::bigint[], $4::text[])
		         AS input(event_id, execution_id, revision, payload)
		    ORDER BY event_id
		    ON CONFLICT (event_id) DO NOTHING
		    RETURNING execution_id, revision
		), queued AS (
		    INSERT INTO execution_state AS s (execution_id, pending_revision)
		    SELECT execution_id, MIN(revision) FROM inserted GROUP BY execution_id ORDER BY execution_id
		    ON CONFLICT (execution_id) DO UPDATE
		    SET pending_revision = EXCLUDED.pending_revision
		    WHERE s.pending_revision IS NULL OR s.pending_revision > EXCLUDED.pending_revision
		)
		SELECT count(*) FROM inserted
	`, eventIDs, executionIDs, revisions, payloads).Scan(&inserted)
	if err != nil {
		return 0, fmt.Errorf("persist inbox batch: %w", err)
	}
	return inserted, nil
}
