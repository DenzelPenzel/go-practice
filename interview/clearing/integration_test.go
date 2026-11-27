package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testDatabase(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("CLEARING_TEST_DSN")
	if dsn == "" {
		t.Skip("set CLEARING_TEST_DSN to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := openPool(ctx, dsn, 8)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var database string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil {
		t.Fatal(err)
	}
	if database != "clearing_test" {
		t.Fatalf("integration tests require clearing_test; connected to %q", database)
	}

	// Hold a transaction lock on a separate connection while this test uses the database.
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := lock.Rollback(ctx); err != nil {
			t.Error(err)
		}
	})
	if _, err := lock.Exec(ctx, "SELECT pg_advisory_xact_lock(1802031075)"); err != nil {
		t.Fatal(err)
	}
	if err := initSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}

	var occupied bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM inbox_events)
		    OR EXISTS (SELECT 1 FROM execution_state)
		    OR EXISTS (SELECT 1 FROM ledger)
	`).Scan(&occupied); err != nil {
		t.Fatal(err)
	}
	if occupied {
		t.Fatal("integration tests require an empty clearing_test database")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "TRUNCATE inbox_events, execution_state, ledger"); err != nil {
			t.Error(err)
		}
	})
	return ctx, pool
}

func loadTestFile(t *testing.T, ctx context.Context, pool *pgxpool.Pool, events ...event) loadStats {
	t.Helper()
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	for _, e := range events {
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	stats, err := loadFile(ctx, pool, path, 3, 3, 2)
	if err != nil {
		t.Fatal(err)
	}
	return stats
}

func testEvent(exec, id string, rev, qty, price int64, kind string) event {
	return event{EventID: id, OrderID: "O17", ExecutionID: exec, Revision: rev, Type: kind, Side: "BUY", Qty: qty, PriceMinor: price}
}

func expectState(t *testing.T, ctx context.Context, pool *pgxpool.Pool, exec, status string, revision int64, want effect) {
	t.Helper()
	var got executionState
	err := pool.QueryRow(ctx, `
		SELECT revision, status, side, qty, price_minor
		FROM execution_state WHERE execution_id=$1
	`, exec).Scan(&got.Revision, &got.Status, &got.Side, &got.Qty, &got.Price)
	if err != nil || got.Revision != revision || got.Status != status || got.effect() != want {
		t.Fatalf("%s state=(%d,%s,%+v) err=%v, want (%d,%s,%+v)",
			exec, got.Revision, got.Status, got.effect(), err, revision, status, want)
	}
}

func expectStatuses(t *testing.T, ctx context.Context, pool *pgxpool.Pool, want map[string]string) {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT event_id, status FROM inbox_events`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var n int
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			t.Fatal(err)
		}
		if status != want[id] {
			t.Errorf("%s status=%s, want %s", id, status, want[id])
		}
		n++
	}
	if rows.Err() != nil || n != len(want) {
		t.Fatalf("inbox rows=%d, want %d: %v", n, len(want), rows.Err())
	}
}

func expectLedger(t *testing.T, ctx context.Context, pool *pgxpool.Pool, exec string, want ...effect) {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT position_delta, cash_delta_minor FROM ledger
		WHERE execution_id=$1 ORDER BY revision
	`, exec)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (effect, error) {
		var e effect
		err := row.Scan(&e.Position, &e.Cash)
		return e, err
	})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%s ledger=%+v, want %+v, err=%v", exec, got, want, err)
	}
}

func TestPostgresReplayAndVersionGap(t *testing.T) {
	ctx, pool := testDatabase(t)
	v1 := testEvent("E2", "v1", 1, 20, 1000, execution)
	v2 := testEvent("E2", "v2", 2, 25, 1000, correction)
	v3 := testEvent("E2", "v3", 3, 30, 1100, correction)
	v4 := testEvent("E2", "v4", 4, 40, 1000, execution)
	v5 := testEvent("E2", "v5", 5, 0, 0, cancel)
	duplicate, conflict := v2, v2
	duplicate.EventID = "z-duplicate"
	conflict.EventID, conflict.Qty = "z-conflict", 28

	if got := loadTestFile(t, ctx, pool, v3, v1, v1); got != (loadStats{Rows: 3, Added: 2}) {
		t.Fatalf("unexpected load %+v", got)
	}
	if n, err := drain(ctx, pool); n != 1 || err != nil {
		t.Fatalf("first drain: n=%d err=%v", n, err)
	}
	expectStatuses(t, ctx, pool, map[string]string{"v1": "APPLIED", "v3": "PENDING"})
	expectState(t, ctx, pool, "E2", "ACTIVE", 1, effect{20, -20000})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000})

	more := []event{v5, v4, v2, duplicate, conflict}
	if got := loadTestFile(t, ctx, pool, more...); got != (loadStats{Rows: 5, Added: 5}) {
		t.Fatalf("unexpected load %+v", got)
	}
	if n, err := drain(ctx, pool); n != 4 || err != nil {
		t.Fatalf("second drain: n=%d err=%v", n, err)
	}
	if got := loadTestFile(t, ctx, pool, append(more, v1, v3)...); got != (loadStats{Rows: 7, Added: 0}) {
		t.Fatalf("unexpected replay %+v", got)
	}
	if n, err := drain(ctx, pool); n != 0 || err != nil {
		t.Fatalf("replay drain: n=%d err=%v", n, err)
	}
	expectStatuses(t, ctx, pool, map[string]string{
		"v1": "APPLIED", "v2": "APPLIED", "v3": "APPLIED", "v4": "APPLIED", "v5": "APPLIED",
		"z-duplicate": "DUPLICATE", "z-conflict": "CONFLICT",
	})
	expectState(t, ctx, pool, "E2", "CANCELLED", 5, effect{})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000}, effect{5, -5000}, effect{5, -8000}, effect{10, -7000}, effect{-40, 40000})
}

func TestPostgresCorrectionAndCancelUseLedgerTotals(t *testing.T) {
	ctx, pool := testDatabase(t)
	loadTestFile(t, ctx, pool,
		testEvent("E2", "v1", 1, 20, 1000, execution),
		testEvent("E2", "v2", 2, 25, 1000, correction),
		testEvent("E3", "other", 1, 10, 1000, execution),
	)
	if n, err := drain(ctx, pool); err != nil || n != 3 {
		t.Fatalf("initial drain: n=%d err=%v", n, err)
	}

	// Diverge the snapshot from the ledger to verify the source of the delta.
	if _, err := pool.Exec(ctx, "UPDATE execution_state SET qty = 100 WHERE execution_id = 'E2'"); err != nil {
		t.Fatal(err)
	}
	loadTestFile(t, ctx, pool, testEvent("E2", "v3", 3, 30, 1100, correction))
	if n, err := drain(ctx, pool); err != nil || n != 1 {
		t.Fatalf("apply correction: n=%d err=%v", n, err)
	}
	expectLedger(t, ctx, pool, "E2", effect{20, -20000}, effect{5, -5000}, effect{5, -8000})
	expectState(t, ctx, pool, "E2", "ACTIVE", 3, effect{30, -33000})

	if _, err := pool.Exec(ctx, "UPDATE execution_state SET qty = 100 WHERE execution_id = 'E2'"); err != nil {
		t.Fatal(err)
	}
	loadTestFile(t, ctx, pool, testEvent("E2", "v4", 4, 0, 0, cancel))
	if n, err := drain(ctx, pool); err != nil || n != 1 {
		t.Fatalf("apply cancellation: n=%d err=%v", n, err)
	}
	expectLedger(t, ctx, pool, "E2", effect{20, -20000}, effect{5, -5000}, effect{5, -8000}, effect{-30, 33000})
	expectState(t, ctx, pool, "E2", "CANCELLED", 4, effect{})
	expectLedger(t, ctx, pool, "E3", effect{10, -10000})
}

func TestPostgresLedgerHistoryKeepsInboxIdentity(t *testing.T) {
	ctx, pool := testDatabase(t)
	loadTestFile(t, ctx, pool,
		testEvent("E2", "ambiguous", 1, 20, 1000, execution),
		testEvent("other", "gap", 3, 30, 1000, correction),
	)
	// Simulate an ambiguous payload that disagrees with the inbox columns.
	if _, err := pool.Exec(ctx, `
		UPDATE inbox_events
		SET payload = payload || '{"execution_id":"other","Execution_id":"E2"}'::jsonb
		WHERE event_id = 'ambiguous'
	`); err != nil {
		t.Fatal(err)
	}
	if n, err := drain(ctx, pool); err != nil || n != 0 {
		t.Fatalf("drain ambiguous payload: n=%d err=%v", n, err)
	}
	expectStatuses(t, ctx, pool, map[string]string{"ambiguous": "CONFLICT", "gap": "PENDING"})
	expectLedger(t, ctx, pool, "other")
	expectState(t, ctx, pool, "other", "UNINITIALIZED", 0, effect{})

	for _, wrong := range []struct {
		executionID string
		revision    int64
	}{{"other", 1}, {"E2", 2}} {
		_, err := pool.Exec(ctx, `
			INSERT INTO ledger (execution_id, revision, event_id, position_delta, cash_delta_minor)
			VALUES ($1, $2, 'ambiguous', 20, -20000)
		`, wrong.executionID, wrong.revision)
		var dbErr *pgconn.PgError
		if !errors.As(err, &dbErr) || dbErr.Code != "23503" {
			t.Fatalf("expected ledger/inbox foreign key to reject %+v: %v", wrong, err)
		}
	}

	var history []effect
	for i, step := range []struct {
		kind         string
		qty, price   int64
		delta, total effect
	}{
		{execution, 20, 1000, effect{-20, 20000}, effect{-20, 20000}},
		{correction, 25, 1100, effect{-5, 7500}, effect{-25, 27500}},
		{correction, 10, 900, effect{15, -18500}, effect{-10, 9000}},
		{cancel, 0, 0, effect{10, -9000}, effect{}},
	} {
		id := []string{"v1", "v2", "v3", "v4"}[i]
		e := testEvent("E2", id, int64(i+1), step.qty, step.price, step.kind)
		e.Side = "SELL"
		loadTestFile(t, ctx, pool, e)
		if n, err := drain(ctx, pool); err != nil || n != 1 {
			t.Fatalf("drain %s: n=%d err=%v", id, n, err)
		}
		history = append(history, step.delta)
		expectLedger(t, ctx, pool, "E2", history...)
		status := "ACTIVE"
		if step.kind == cancel {
			status = "CANCELLED"
		}
		expectState(t, ctx, pool, "E2", status, e.Revision, step.total)
	}
}

func TestPostgresCancelClassifiesFutureRevisionsAcrossGaps(t *testing.T) {
	ctx, pool := testDatabase(t)
	v2 := testEvent("E2", "v2", 2, 0, 0, cancel)
	loadTestFile(t, ctx, pool,
		testEvent("E2", "v1", 1, 20, 1000, execution),
		v2,
		testEvent("E2", "v3", 3, 30, 1000, correction),
		testEvent("E2", "v5", 5, 50, 1000, correction),
	)
	if n, err := drain(ctx, pool); err != nil || n != 2 {
		t.Fatalf("initial drain: n=%d err=%v", n, err)
	}
	v2.EventID = "cancel-copy"
	loadTestFile(t, ctx, pool, v2, testEvent("E2", "v10", 10, 10, 1000, execution))
	if n, err := drain(ctx, pool); err != nil || n != 0 {
		t.Fatalf("drain after cancel: n=%d err=%v", n, err)
	}
	expectStatuses(t, ctx, pool, map[string]string{
		"v1": "APPLIED", "v2": "APPLIED", "cancel-copy": "DUPLICATE",
		"v3": "CONFLICT", "v5": "CONFLICT", "v10": "CONFLICT",
	})
	expectState(t, ctx, pool, "E2", "CANCELLED", 2, effect{})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000}, effect{-20, 20000})
}

type claimQueryKey struct{}

type drainClaimTracer struct {
	emptyClaims chan<- struct{}
}

func (t drainClaimTracer) TraceQueryStart(
	ctx context.Context,
	_ *pgx.Conn,
	data pgx.TraceQueryStartData,
) context.Context {
	if strings.Contains(data.SQL, "SKIP LOCKED") {
		return context.WithValue(ctx, claimQueryKey{}, true)
	}
	return ctx
}

func (t drainClaimTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if ctx.Value(claimQueryKey{}) == true && data.Err == nil && data.CommandTag.String() == "SELECT 0" {
		select {
		case t.emptyClaims <- struct{}{}:
		default:
		}
	}
}

func TestPostgresDrainRecoversAfterConcurrentRollback(t *testing.T) {
	ctx, pool := testDatabase(t)
	loadTestFile(t, ctx, pool, testEvent("E2", "v1", 1, 20, 1000, execution))
	if n, err := drain(ctx, pool); err != nil || n != 1 {
		t.Fatalf("initial drain: n=%d err=%v", n, err)
	}
	loadTestFile(t, ctx, pool, testEvent("E2", "v2", 2, 30, 1100, correction))

	gate, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(ctx)
	if _, err := gate.Exec(ctx, `
		SELECT execution_id FROM execution_state WHERE execution_id = 'E2' FOR UPDATE;
		INSERT INTO ledger VALUES ('E2', 2, 'v2', 10, -13000);
		UPDATE inbox_events SET status = 'APPLIED' WHERE event_id = 'v2';
	`); err != nil {
		t.Fatal(err)
	}

	emptyClaims := make(chan struct{}, applyWorkers)
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = drainClaimTracer{emptyClaims: emptyClaims}
	drainPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(drainPool.Close)
	drainCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var applied int64
	var drainErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		applied, drainErr = drain(drainCtx, drainPool)
	}()
	defer func() {
		cancel()
		<-done
	}()

	// Every worker must have skipped E2 before it becomes claimable again.
	for range applyWorkers {
		select {
		case <-emptyClaims:
		case <-drainCtx.Done():
			t.Fatal("workers did not skip the locked execution", drainCtx.Err())
		}
	}
	if err := gate.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	if drainErr != nil || applied != 1 {
		t.Fatalf("drain after concurrent rollback: applied=%d err=%v", applied, drainErr)
	}
	expectStatuses(t, ctx, pool, map[string]string{"v1": "APPLIED", "v2": "APPLIED"})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000}, effect{10, -13000})
	expectState(t, ctx, pool, "E2", "ACTIVE", 2, effect{30, -33000})
}

func TestPostgresDrainAppliesCancelAfterConcurrentCorrection(t *testing.T) {
	ctx, pool := testDatabase(t)
	loadTestFile(t, ctx, pool, testEvent("E2", "v1", 1, 20, 1000, execution))
	if n, err := drain(ctx, pool); err != nil || n != 1 {
		t.Fatalf("initial drain: n=%d err=%v", n, err)
	}
	loadTestFile(t, ctx, pool,
		testEvent("E2", "v3", 3, 0, 0, cancel),
		testEvent("E2", "v2", 2, 30, 1100, correction),
	)

	// Pause the correction after it writes ledger and inbox, before its commit.
	if _, err := pool.Exec(ctx, `
		CREATE FUNCTION pause_e2_correction() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		    PERFORM pg_advisory_xact_lock(1802031076);
		    RETURN NEW;
		END;
		$$;
		CREATE TRIGGER pause_e2_correction BEFORE UPDATE OF revision ON execution_state
		FOR EACH ROW WHEN (NEW.execution_id = 'E2' AND NEW.revision = 2)
		EXECUTE FUNCTION pause_e2_correction();
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, `
			DROP TRIGGER pause_e2_correction ON execution_state;
			DROP FUNCTION pause_e2_correction();
		`); err != nil {
			t.Error(err)
		}
	})

	emptyClaims := make(chan struct{}, applyWorkers)
	drainConfig := pool.Config()
	drainConfig.ConnConfig.Tracer = drainClaimTracer{emptyClaims: emptyClaims}
	drainPool, err := pgxpool.NewWithConfig(ctx, drainConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(drainPool.Close)

	gate, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var drainDone chan struct{}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = gate.Rollback(cleanupCtx)
		if drainDone != nil {
			<-drainDone
		}
	}()
	if _, err := gate.Exec(ctx, "SELECT pg_advisory_xact_lock(1802031076)"); err != nil {
		t.Fatal(err)
	}
	var gatePID int32
	if err := gate.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&gatePID); err != nil {
		t.Fatal(err)
	}

	var applied int64
	var drainErr error
	drainDone = make(chan struct{})
	go func() {
		defer close(drainDone)
		applied, drainErr = drain(ctx, drainPool)
	}()

	waitCtx, stopWaiting := context.WithTimeout(ctx, 5*time.Second)
	defer stopWaiting()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		err := pool.QueryRow(waitCtx, `
			SELECT EXISTS (
			    SELECT 1 FROM pg_stat_activity
			    WHERE wait_event_type = 'Lock'
			      AND wait_event = 'advisory'
			      AND $1 = ANY(pg_blocking_pids(pid))
			)
		`, gatePID).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-drainDone:
			t.Fatalf("drain returned before the correction barrier: %v", drainErr)
		case <-waitCtx.Done():
			t.Fatalf("correction did not reach the barrier: %v", waitCtx.Err())
		case <-ticker.C:
		}
	}

	// Each other worker gets an empty claim and exits its loop.
	for skipped := 0; skipped < applyWorkers-1; skipped++ {
		select {
		case <-emptyClaims:
		case <-drainDone:
			t.Fatalf("drain returned while correction was blocked: %v", drainErr)
		case <-waitCtx.Done():
			t.Fatalf("only %d workers skipped locked E2: %v", skipped, waitCtx.Err())
		}
	}
	expectStatuses(t, ctx, pool, map[string]string{"v1": "APPLIED", "v2": "PENDING", "v3": "PENDING"})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000})

	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-drainDone
	if drainErr != nil || applied != 2 {
		t.Fatalf("drain must finish both revisions: applied=%d err=%v", applied, drainErr)
	}
	expectStatuses(t, ctx, pool, map[string]string{"v1": "APPLIED", "v2": "APPLIED", "v3": "APPLIED"})
	expectState(t, ctx, pool, "E2", "CANCELLED", 3, effect{})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000}, effect{10, -13000}, effect{-30, 33000})

	var total effect
	err = pool.QueryRow(ctx, `
		SELECT SUM(position_delta)::bigint, SUM(cash_delta_minor)::bigint
		FROM ledger WHERE execution_id = 'E2'
	`).Scan(&total.Position, &total.Cash)
	if err != nil || total != (effect{}) {
		t.Fatalf("ledger after cancellation: total=%+v err=%v", total, err)
	}
}

func TestPostgresDuplicateEventDoesNotBlockLoadBatch(t *testing.T) {
	ctx, pool := testDatabase(t)
	original := testEvent("E2", "ev2", 1, 20, 1000, execution)
	loadTestFile(t, ctx, pool, original)

	replay := original
	replay.Qty = 25
	var batch []stagedEvent
	for _, e := range []event{replay, testEvent("E3", "ev3", 1, 30, 1000, execution)} {
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		batch = append(batch, stagedEvent{event: e, raw: raw})
	}
	if n, err := loadBatch(ctx, pool, batch); n != 1 || err != nil {
		t.Fatalf("expected only the new event to be inserted: n=%d err=%v", n, err)
	}
	if n, err := drain(ctx, pool); n != 2 || err != nil {
		t.Fatalf("drain after skipping replay: n=%d err=%v", n, err)
	}
	expectStatuses(t, ctx, pool, map[string]string{"ev2": "APPLIED", "ev3": "APPLIED"})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000})
	expectLedger(t, ctx, pool, "E3", effect{30, -30000})
}

func TestPostgresSkipLockedAndRollback(t *testing.T) {
	ctx, pool := testDatabase(t)
	loadTestFile(t, ctx, pool,
		testEvent("E2", "ev2", 1, 20, 1000, execution),
		testEvent("E3", "ev3", 1, 30, 1000, execution),
	)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var locked string
	err = tx.QueryRow(ctx, `SELECT execution_id FROM execution_state WHERE execution_id = 'E2' FOR UPDATE`).Scan(&locked)
	if err != nil || locked != "E2" {
		t.Fatalf("lock E2: got %q, err=%v", locked, err)
	}

	applyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if n, applied, err := applyBatch(applyCtx, pool); n != 1 || applied != 1 || err != nil {
		t.Fatalf("expected to skip locked E2 and apply E3: n=%d applied=%d err=%v", n, applied, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	// Make the state update fail after the ledger and inbox writes.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE execution_state ADD CONSTRAINT reject_e2_revision
		CHECK (execution_id <> 'E2' OR revision = 0)
	`); err != nil {
		t.Fatal(err)
	}
	const dropConstraint = "ALTER TABLE execution_state DROP CONSTRAINT IF EXISTS reject_e2_revision"
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, dropConstraint); err != nil {
			t.Error(err)
		}
	})
	_, _, err = applyBatch(ctx, pool)
	var dbErr *pgconn.PgError
	if !errors.As(err, &dbErr) || dbErr.ConstraintName != "reject_e2_revision" {
		t.Fatalf("expected the state update to fail: %v", err)
	}
	expectStatuses(t, ctx, pool, map[string]string{"ev2": "PENDING", "ev3": "APPLIED"})
	expectState(t, ctx, pool, "E2", "UNINITIALIZED", 0, effect{})
	expectLedger(t, ctx, pool, "E2")
	expectLedger(t, ctx, pool, "E3", effect{30, -30000})

	if _, err := pool.Exec(ctx, dropConstraint); err != nil {
		t.Fatal(err)
	}
	if n, err := drain(ctx, pool); n != 1 || err != nil {
		t.Fatalf("drain after rollback: n=%d err=%v", n, err)
	}
	expectState(t, ctx, pool, "E2", "ACTIVE", 1, effect{20, -20000})
	expectLedger(t, ctx, pool, "E2", effect{20, -20000})
}

func TestPostgresReadReplica(t *testing.T) {
	dsn := os.Getenv("CLEARING_TEST_READ_DSN")
	if dsn == "" {
		t.Skip("set CLEARING_TEST_READ_DSN to run replication test")
	}
	ctx, pool := testDatabase(t)
	loadTestFile(t, ctx, pool, testEvent("E2", "ev2", 1, 20, 1000, execution))
	if n, err := drain(ctx, pool); n != 1 || err != nil {
		t.Fatalf("drain: n=%d err=%v", n, err)
	}
	var lsn string
	if err := pool.QueryRow(ctx, "SELECT pg_current_wal_lsn()::text").Scan(&lsn); err != nil {
		t.Fatal(err)
	}
	readPool, err := openPool(ctx, dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer readPool.Close()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var replica, caughtUp bool
		err := readPool.QueryRow(ctx, `
			SELECT pg_is_in_recovery(), COALESCE(pg_last_wal_replay_lsn() >= $1::text::pg_lsn, false)
		`, lsn).Scan(&replica, &caughtUp)
		if err != nil || !replica {
			t.Fatalf("expected recovery on read DSN: recovery=%v err=%v", replica, err)
		}
		if caughtUp {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("replica did not replay LSN %s: %v", lsn, ctx.Err())
		case <-ticker.C:
		}
	}
	expectStatuses(t, ctx, readPool, map[string]string{"ev2": "APPLIED"})
	expectState(t, ctx, readPool, "E2", "ACTIVE", 1, effect{20, -20000})
	expectLedger(t, ctx, readPool, "E2", effect{20, -20000})
}
