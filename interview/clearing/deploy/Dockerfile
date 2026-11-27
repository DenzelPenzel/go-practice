FROM postgres:17-alpine AS primary
COPY --chmod=644 primary-init.sh /docker-entrypoint-initdb.d/10-replication.sh

FROM postgres:17-alpine AS replica
COPY --chmod=644 replica.sh /usr/local/bin/replica.sh
ENTRYPOINT ["sh", "/usr/local/bin/replica.sh"]

FROM postgres:17-alpine AS pgbouncer
RUN apk add --no-cache pgbouncer
COPY --chmod=644 pgbouncer.ini userlist.txt /etc/pgbouncer/
USER postgres
ENTRYPOINT ["pgbouncer", "/etc/pgbouncer/pgbouncer.ini"]
