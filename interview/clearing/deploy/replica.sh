#!/bin/sh
set -eu

if [ "$(id -u)" = 0 ]; then
    mkdir -p "$PGDATA"
    chown postgres:postgres "$PGDATA"
    chmod 0700 "$PGDATA"
    exec gosu postgres sh "$0"
fi

if [ ! -s "$PGDATA/PG_VERSION" ]; then
    pg_basebackup -h primary -U clearing -D "$PGDATA" --wal-method=stream --write-recovery-conf
fi

exec postgres -c hot_standby=on
