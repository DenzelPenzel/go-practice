#!/usr/bin/env bash
#
# Generates a chronologically sorted NDJSON stream of send_message events
#
# Usage: ./gen_events.sh [out_file] [size_mb]
#
# USERS, CHANNELS, DAYS and SEED can be overridden through the environment,
# for example: USERS=200000 DAYS=1 ./gen_events.sh in.ndjson 50

set -euo pipefail

out=${1:-in.ndjson}
size_mb=${2:-100}
users=${USERS:-50000}
channels=${CHANNELS:-5000}
days=${DAYS:-2}
seed=${SEED:-42}

# Events start at 2026-10-01T00:00:00Z
start=1790812800

awk -v seed="$seed" -v size_mb="$size_mb" -v users="$users" \
	-v channels="$channels" -v days="$days" -v start="$start" '
# civil turns days since 1970-01-01 into YYYY-MM-DD, macOS awk has no strftime
function civil(z,   era, doe, yoe, y, doy, mp, d, m) {
	z += 719468
	era = int(z / 146097)
	doe = z - era * 146097
	yoe = int((doe - int(doe / 1460) + int(doe / 36524) - int(doe / 146096)) / 365)
	y = yoe + era * 400
	doy = doe - (365 * yoe + int(yoe / 4) - int(yoe / 100))
	mp = int((5 * doy + 2) / 153)
	d = doy - int((153 * mp + 2) / 5) + 1
	m = mp < 10 ? mp + 3 : mp - 9
	if (m <= 2) y++
	return sprintf("%04d-%02d-%02d", y, m, d)
}

function iso(t,   d, s) {
	d = int(t / 86400)
	if (!(d in day)) day[d] = civil(d)
	s = t - d * 86400
	return sprintf("%sT%02d:%02d:%02dZ", day[d], int(s / 3600), int(s % 3600 / 60), s % 60)
}

BEGIN {
	srand(seed)
	target = size_mb * 1024 * 1024
	span = days * 86400

	while (bytes < target) {
		# Low user ids are picked far more often, like power users and bots
		u = int(users * rand() ^ 2) + 1
		t = start + int(rand() * span)

		# Session length is roughly exponential with a mean of 12 messages
		k = 1 + int(-log(1 - rand()) * 12)

		for (i = 0; i < k && bytes < target; i++) {
			# Each user mostly writes to one of their four favourite channels
			j = int(4 * rand() ^ 2)
			c = (u * 7919 + j * 104729) % channels + 1

			line = sprintf("{\"event_name\":\"send_message\",\"timestamp\":\"%s\",\"user_id\":\"%d\",\"channel_id\":\"%d\"}", iso(t), u, c)
			print line
			bytes += length(line) + 1

			r = rand()
			if (r < 0.80) {
				t += 1 + int(rand() * 120)
			} else if (r < 0.97) {
				t += 120 + int(rand() * 480)
			} else if (r < 0.99) {
				t += 1200 + int(rand() * 600)
			} else {
				# Exactly 30 minutes still belongs to the same session
				t += 1800
			}
		}
	}
}' | LC_ALL=C sort > "$out"

# Every line shares the same prefix up to the fixed width timestamp, so a
# plain byte-wise sort orders the events chronologically

first=$(head -1 "$out" | cut -d'"' -f8)
last=$(tail -1 "$out" | cut -d'"' -f8)
echo "$out: $(wc -l < "$out" | tr -d ' ') events, $(( $(wc -c < "$out") / 1024 / 1024 ))MB, $first .. $last"
