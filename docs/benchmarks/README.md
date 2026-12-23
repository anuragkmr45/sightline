# Measurements and verification

[Overview](../../README.md) · [Recorded results](results.json) · [Engineering cases](../Sightline_Engineering_Case_Study.md) · [Next experiments](../architecture/roadmap.md)

**What was measured** · Local relay routing, SQLite queries and bounded storage behavior at [448f25b](https://github.com/anuragkmr45/sightline/commit/448f25be80f8b5db3ef5350442d6318b452b7e0c). The two additional Go experiments in this documentation use that revision's unchanged application code. No customer traffic, GPU throughput or historic release comparison is implied.

**Environment** · 23 December 2026, Apple M4, 10 logical CPUs, 16 GiB RAM, macOS 26.5.2 arm64, Go 1.24.13 with CGO and a system C compiler. File-backed SQLite used the relay defaults of one open connection, WAL on this host, synchronous NORMAL and a 15 s busy timeout. The default build reported that FTS5 was unavailable and used the search fallback. No external cameras or trained models participated.

## Verified measurements

### Timeline lookup

**Question** · When a reviewer chooses an identity, how much work does SQLite need to fetch the latest 20 sightings?

![Median time for the same ordered ID query, 1,136.7 microseconds for a scan and 30.3 with the existing index](../assets/lookup.svg)

The [test](timeline_test.go) builds a fresh temporary database on each of three runs. It inserts 20,000 sightings using the relay store, with 100 synthetic identities, four camera IDs and one-second steps. Each identity has 200 observations. One reader asks for the latest 20 of `demo-42`. Ten warm-ups per path precede 100 measured queries per path, per database. The first two queries alternate order. Every call must return the same ordered IDs.

| Run | Forced scan | Indexed IDs | Full relay method |
| --- | ---: | ---: | ---: |
| 1 | 1,119.375 / 1,153.375 | 30.000 / 35.042 | 153.375 / 173.125 |
| 2 | 1,136.708 / 1,151.042 | 30.333 / 32.583 | 153.125 / 161.041 |
| 3 | 1,143.125 / 1,179.792 | 30.292 / 32.958 | 152.875 / 163.083 |

Values are **p50 / p95 in microseconds**, nearest rank within each run. The [JSON](results.json) preserves the nanosecond summaries. Time includes the Go call and row consumption. Population, plan inspection and result comparison are outside the timing interval.

1. **Control.** `NOT INDEXED` on this statement forces a scan and temporary sort. It makes no schema changes.
2. **Indexed.** The identical ID projection lets the planner choose [the existing index](../../application/relay/database.go#L572) on `(global_person_id, created_at DESC)`. The test checks the plan using `EXPLAIN QUERY PLAN`. SQLite can read in order and stop at the limit. See [SQLite on combining search and sort](https://www.sqlite.org/queryplanner.html#searching_and_sorting_at_the_same_time).
3. **Application path.** [QueryPersonTimeline](../../application/relay/timeline.go#L395) reads full records including evidence and review fields. Its median of run medians was **153.125 µs**. It does more work than either ID-only query.

For the first two columns, the reduction in median time is `100 × (1 − 30,292 / 1,136,708) = 97.3%`. This isolates a query-plan effect on a warm, selective read. It is not an API latency claim or a speedup between releases. HTTP, authentication, images, concurrent writes and cold starts need separate measurements.

### Routing and failover

[Relay replay](../verification/relay_flow_test.go) · Ten independent runs. Each uses temporary SQLite, loopback WebSockets, two scripted adapters in one PPE pool and four simulated camera IDs. Ten rounds generate one grayscale JPEG per camera per round, 17–26 pixels wide by 16 high. Clients check the returned bytes. These tiny fixtures test correctness, not media bandwidth.

| Phase | Adapter A | Adapter B |
| --- | ---: | ---: |
| First 32 batches | 16 | 16 |
| Next 8 after B leaves | 8 | Offline |

Each run verified **40 image downloads, 40 replies and exactly 8 expected alert IDs** in SQLite. The other 32 were overlay-only results. The test waits for the registry to report one remaining client. It does not time failover, interrupt an active job or exercise the decoder, engine, model or browser. There is no before-and-after baseline.

### When storage stops draining

[Stall experiment](../verification/pressure_test.go) · Three runs, 300 distinct synthetic violations per run. Hold the first write before SQLite, wait for all events to reach the bus, then release the writer. Each run produced **257 stored, 43 dropped, zero write errors**. One write was active and 256 were waiting. A full queue drops work before a database error can be counted.

This deliberately tests a different workload from the replay. It is neither a normal loss rate nor a throughput limit. A passing test means the counts reconcile. It exposes the need for [durable acknowledgment](../architecture/roadmap.md#p0--first-use-and-durable-evidence).

### Retrieval smoke check

The [evaluation](../../application/relay/rag_eval_test.go) used the same [four seeded questions](../../application/relay/testdata/rag_eval_smoke.json) on three fresh runs. Recall at 10 and mean reciprocal rank were both 1.000 on each run. The fixture checks known source and event IDs with a deterministic answer builder. It gives no estimate of general language-model accuracy. Millisecond timing rounded to zero and is unsuitable for a latency claim.

## Reproduce the experiments

Start in the repository root with Go 1.24, CGO, a C compiler and permission to open loopback test sockets. The first run downloads Go modules. No personal camera data or dashboard sign-in is needed.

```bash
cd application/relay
export CGO_ENABLED=1
go test -count=10 -timeout=90s -v ../../docs/verification/relay_flow_test.go
go test -count=3 -timeout=75s -v -run '^TestStalledStoreAccounting$' \
  ../../docs/verification/relay_flow_test.go ../../docs/verification/pressure_test.go
go test -count=3 -timeout=180s -v ../../docs/benchmarks/timeline_test.go
go test -count=3 -v -run '^TestRAGEvaluationSmokeDataset$' .
```

## Test matrix

The following checks ran separately from the experiments. Go counts include top-level tests only. The retrieval smoke test is part of the relay suite. These are test counts, not statement coverage.

| Scope | Result | What ran |
| --- | ---: | --- |
| Go node | 26 passed | Framing, protocol and connection tests |
| Go relay | 150 passed | Routing, persistence, identities, queries and lifecycle |
| Bun 1.3.5 | 16 passed | Adapter mapping and parsing, 54 assertions |
| Python 3.12.12 | 6 passed | Query-worker regression suite only |
| Dashboard and engine | Built | Vite production build and Bun bundle |
| Go entry points | Built | Native relay, node and [dashboard demo](../verification/demo/main.go) |
| Docker Compose 5.1.4 | Parsed | Base and resilient definitions with core, CV and LLM enabled |

From the repository root, use a clean checkout. Some Go tests write temporary database sidecars. The browser build used normal `bun install` because Bun 1.3.5 requested lockfile changes with a frozen install. Review any local lockfile diff separately. The Python check used uv 0.9.18 with just the dependencies below.

```bash
(cd application/node && CGO_ENABLED=1 go test -count=1 -timeout=120s ./...)
(cd application/relay && CGO_ENABLED=1 go test -count=1 -timeout=120s ./...)
(cd application/app && bun install && bun run build)
(cd engine && bun install && bun test src && bun build index.ts --target=bun --outdir "$(mktemp -d)")
(cd engine/py && uv run --no-project --python 3.12 --with fastapi==0.168.4 --with httpx==0.29.0 \
  python -m unittest discover -s test -p 'test_worker_query_llm_regression.py')
```

The [operator guide](../../DOCKER_COMPOSE_GUIDE.md) covers configuration checks. The [dashboard captures](../demo-images.md) used a temporary relay and seeded records. A separate Chrome pass signed in through the UI, confirmed that Investigate and Timeline loaded snapshots, and opened Performance and Control. A full Compose startup, physical RTSP decode, model downloads, sustained GPU operation and field accuracy were outside this run.

## Settings, constraints and estimates

| Category | Value | Meaning |
| --- | --- | --- |
| Default | [15 fps](../../application/relay/camera_table.go#L36) | Processing setting for new cameras. Positive camera settings override the relay fallback. |
| Default | [10 frames](../../.env.example#L14) | Root Compose batch. The [relay development template](../../application/relay/.env.example) instead sets 1. |
| Default | [1 image per job](../../engine/src/relay_worker_adapter.ts#L48) | Newest image in a full batch. The adapter can also skip batches under pressure. |
| Default | [6 reads, 120 s](../../application/relay/cv/storage.go#L38) | In-memory frame allowance and cleanup age. The sweep period is half the configured age. |
| Enforced | [16 MiB](../../application/node/conn.go#L12) | Node message bound. |
| Enforced | [2 MiB](../../engine/src/handle_ws_message.ts#L13) | Engine resource data check per item. |
| Enforced | [500 rows](../../application/relay/timeline.go#L400) | Maximum per person timeline query. |
| Enforced | [256 writes](../../application/relay/cv/worker_registry.go#L146) | Buffered write requests excluding the active write. |

**Calculation** · Four cameras × 15 accepted JPEGs/s ÷ 10 frames per full batch × 1 selected frame gives 6 selected images/s for one detector, or 1.5 per camera. At 80 KiB each, retaining all 60 incoming JPEGs/s for 120 seconds would take about 563 MiB before metadata. Reads, sweep timing, partial batches and throttling change the result.

**Proposed targets** · First require all 300 synthetic IDs to survive a stalled writer and restart exactly once. For a pilot, agree on incident duration, acceptable false alerts per camera-hour and p95 time to a readable alert before testing. Measure per-camera gaps, CPU, GPU memory, bytes transferred and disk growth on the actual hardware. See [the evaluation plan](../architecture/intelligence.md#evaluation-plan).
