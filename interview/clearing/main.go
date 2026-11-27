package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

const (
	writeDSN = "postgres://clearing:clearing@127.0.0.1:16432/clearing_rw?sslmode=disable"
	readDSN  = "postgres://clearing:clearing@127.0.0.1:16432/clearing_ro?sslmode=disable"

	writePoolSize  = 20
	parserCount    = 4
	loaderCount    = 2
	loadBatchSize  = 10_000
	applyWorkers   = 6
	applyBatchSize = 250
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func openPool(ctx context.Context, dsn string, maxConns int) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	config.MaxConns = int32(maxConns)
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	return pgxpool.NewWithConfig(ctx, config)
}

func initSchema(ctx context.Context, pool *pgxpool.Pool) error {
	// Serialize startup DDL across import processes. The lock ends at commit.
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1802031074)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema, pgx.QueryExecModeSimpleProtocol)
		return err
	})
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: clearinglab ingest -file PATH | inspect [-source primary|replica]")
	}
	switch args[0] {
	case "ingest":
		return runIngest(ctx, args[1:], out)
	case "inspect":
		return runInspect(ctx, args[1:], out)
	default:
		return fmt.Errorf("unknown command %q; use ingest or inspect", args[0])
	}
}

func runIngest(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	file := fs.String("file", "", "path to a stable JSONL file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" || fs.NArg() != 0 {
		return errors.New("usage: clearinglab ingest -file PATH")
	}

	pool, err := openPool(ctx, envOr("CLEARING_WRITE_DSN", writeDSN), writePoolSize)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := initSchema(ctx, pool); err != nil {
		return fmt.Errorf("initialize primary: %w", err)
	}

	start := time.Now()
	stats, err := loadFile(
		ctx,
		pool,
		*file,
		parserCount,
		loaderCount,
		loadBatchSize,
	)
	fmt.Fprintf(out, "load rows=%d inserted=%d elapsed=%s\n", stats.Rows, stats.Added, time.Since(start).Round(time.Millisecond))
	if err != nil {
		return err
	}

	start = time.Now()
	n, err := drain(ctx, pool)
	fmt.Fprintf(out, "apply ledger_entries=%d elapsed=%s\n", n, time.Since(start).Round(time.Millisecond))
	return err
}

func runInspect(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	source := fs.String("source", "replica", "primary or replica")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: clearinglab inspect [-source primary|replica]")
	}
	var dsn string
	switch *source {
	case "primary":
		dsn = envOr("CLEARING_WRITE_DSN", writeDSN)
	case "replica":
		dsn = envOr("CLEARING_READ_DSN", readDSN)
	default:
		return fmt.Errorf("source must be primary or replica")
	}
	pool, err := openPool(ctx, dsn, 1)
	if err != nil {
		return err
	}
	defer pool.Close()

	var raw json.RawMessage
	err = pool.QueryRow(ctx, `
		SELECT jsonb_build_object(
		    'on_replica', pg_is_in_recovery(),
		    'inbox_counts', COALESCE((
		        SELECT jsonb_object_agg(status, n)
		        FROM (SELECT status, count(*) AS n FROM inbox_events GROUP BY status) AS counts
		    ), '{}'),
		    'executions', (SELECT count(*) FROM execution_state),
		    'ledger_entries', (SELECT count(*) FROM ledger)
		)
	`).Scan(&raw)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(raw)
}
