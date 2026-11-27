#!/bin/sh
set -eu
# Container-only lab network. The role still requires password authentication.
printf '\nhost replication clearing all scram-sha-256\n' >> "$PGDATA/pg_hba.conf"
