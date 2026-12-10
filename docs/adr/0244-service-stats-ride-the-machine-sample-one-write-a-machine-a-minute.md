# Service stats ride the machine sample, one write a machine a minute

When a machine slows down, the team asks which service ate the memory, and the answer was gone once the container
restarted. Machine metrics (ADR 0221) already bring a runner's sample once a minute; this extends that sample down to
each container, without a second frame, loop or schedule.

Decision: the server's `metrics_wanted` now carries `stats_wanted`, and a runner that reads it adds `stats` to each
`machine_metrics`: every running container's CPU (thousandths of a core, as `docker stats` reads it) and memory in use
and its limit, the biggest 64 by memory, a name over 128 bytes or a line docker could not measure left out. On Linux a
container with no memory limit reports the host's memory as its limit. A Windows container prints no limit at all and
is left out, so a Windows container host charts nothing yet. The deploy domain subscribes to the same internal
`runner.machine_metrics` topic, matches each container to a stack service on that machine by the name its deploy
observed (or compose's `<project>-<service>-<n>` for a replica), adds replicas up, drops any container no stack holds,
and stores the machine's minute in one transaction. It publishes one `stack.stats_sampled` per machine minute naming
the stacks written, which refetches only those stacks' open charts.

- **Both directions stay connected.** An older runner ignores `stats_wanted` and sends the sample alone, which stores
  nothing for stacks. A newer runner asked by a server that predates the field never sends stats. The frame validator
  holds each value to a bound (64 containers, 128-byte names, 1,024 cores, a limit of 1 byte to 1 PiB, used within
  limit), and the deploy side holds its mirror to the same bounds, so 64 of them never overflow a service's sum.
- **The host is the ceiling.** Containers with no limit each report the whole machine, so summing them would chart a
  10-service stack against ten machines. Each container's limit, and each service's sum, stops at the memory the same
  sample reports for the host, and the read returns the host's memory so the stack's total stops there too; a service
  with real limits keeps its own.
- **Per service, not per container.** A container's name changes with every recreate and replica; the service is what
  the Overview, the logs and the outages already name. A container Nexul did not deploy is never stored.
- **Sampled whether anyone watches.** The question comes after the slowdown, so history must already be there; the cost
  is bounded below, and the runner already reads Docker for crashes. There is no switch of its own: stats are asked for
  only with the machine-metrics ask, so that ask is the only off switch, and every server makes it today.
- **Two grains in one table.** `service_stats` is keyed `(stack_id, grain, minute, service)`, `WITHOUT ROWID`, cascading
  from `stacks`. Each write upserts the minute (grain 60, kept two hours) and folds it into its 15-minute slot (grain
  900, kept seven days), each measure keeping its highest value, so a slot is its worst minute and a redelivery changes
  nothing. The hour view reads minutes; the day and week read slots, folded to at most 360 points.
- **One write a machine a minute, four statements at any size.** The rows go in as one JSON array (`json_each`), so the
  transaction is two upserts and two prunes whether the machine carries one service or 64. The prune deletes the written
  stacks' rows past each grain's retention through the primary key, forced with `INDEXED BY`, since this database never
  runs `ANALYZE`; a test asserts the plan and the statement count.
- **Read like the stack.** `GET /api/stacks/{id}/stats?hours=1..168` and `stack_get`'s `stats_hours` read through the
  stack's own read, so whoever can open the stack sees its services and nobody else. The live frame reaches whoever
  reads one of the stacks it names, checked once per machine minute and stopping at the first readable stack; it names
  stack ids only.

The arithmetic, for 50 machines of 40 services each. A row measured 79.5 bytes on SQLite pages (up to about 100 once
inserts from many stacks interleave). Each service keeps 120 minute rows and 672 slot rows: 792 rows, about 63 KB. A
machine of 40 services holds 31,680 rows, about 2.5 to 3.2 MB; 50 machines hold 1.58 million rows, about 126 to 158 MB,
and at the 64-container cap about 200 to 250 MB. Nightly backups copy the whole database and keep 7 by default, so the
samples cost about seven times that in the backup bucket: 0.9 to 1.1 GB at 50 × 40. The write load is 50 transactions a
minute, under one a second, each upserting 80 rows and deleting the 40 that aged out; one machine's 40-service minute
held the writer 0.66 ms at the median with 4.2 million rows in the table. A one-machine instance with 15 services holds
about 1 MB. A stack whose machine stops reporting keeps its last rows (at most 792 a service) until it reports again or
is deleted.

The MCP text budget does not rise: `stack_get` paid for `stats_hours` by dropping text its `logs` parameter repeated.

Rejected: a row per container (names churn, and an unrelated container on the machine would be stored), a frame or loop
of its own (a second read of Docker a minute and a second compatibility dance), a rollup job (the upsert folds as it
writes), minute rows for a whole day (two thirds of the disk for a day view that reads as well in 15-minute slots),
sampling every 30 seconds as first sketched (doubles the writes for a chart drawn a minute at a time), a frame per stack
(one permission read per browser per stack each minute), network and disk per container, thresholds, and
out-of-memory marks on the chart, which wait for their own features.

Decided 2026-12-10.
