#!/usr/bin/env bash
set -euo pipefail

case "${1:-10K}" in
    10K|10k) rows=10000 ;;
    10M|10m) rows=10000000 ;;
    *) echo "Usage: $0 [10K|10M] > events.jsonl" >&2; exit 2 ;;
esac
if (( $# > 1 )); then
    echo "Usage: $0 [10K|10M] > events.jsonl" >&2
    exit 2
fi

LC_ALL=C awk -v rows="$rows" '
    function fill(rev, kind, qty, price) {
        printf "{\"event_id\":\"ev%d-%d\",\"order_id\":\"O%d\",\"execution_id\":\"E%d\",\"revision\":%d,\"type\":\"%s\",\"side\":\"%s\",\"qty\":%d,\"price_minor\":%d}\n",
            i, rev, order, i, rev, kind, side, qty, price
    }
    BEGIN {
        for (i = 1; i <= rows / 5; i++) {
            order = int((i - 1) / 3) + 1
            side = order % 2 ? "BUY" : "SELL"
            fill(2, "CORRECTION", 25, 1000)
            fill(1, "EXECUTION", 20, 1000)
            fill(2, "CORRECTION", 25, 1000)
            fill(3, "CORRECTION", 30, 1100)
            if (i % 2)
                printf "{\"event_id\":\"ev%d-4\",\"order_id\":\"O%d\",\"execution_id\":\"E%d\",\"revision\":4,\"type\":\"CANCEL\"}\n", i, order, i
            else
                fill(4, "EXECUTION", 40, 1000)
        }
    }
'
