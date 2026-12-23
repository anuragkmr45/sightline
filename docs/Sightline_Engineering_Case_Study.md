# Eight engineering decisions behind Sightline

[Product](../README.md) · [Architecture](architecture/system.md) · [Experiments](benchmarks/README.md) · [Release priorities](architecture/roadmap.md)

A warehouse supervisor sees a safety alert. Which camera captured it, what did the detector see, and can the next shift retrieve the same evidence? Sightline connects live video, computer vision and incident history so an operator can answer those questions.

![Simulated receiving bay with a worker scanning a carton](../application/app/public/marketing/shots/receiving-bay.jpg)

## How to read the cases

Implementation descriptions follow the linked source. Statements marked **Recorded intent** come from code comments or tests. **Design assessment** explains an alternative and its trade-offs inferred during the review. A measured outcome is reported only where a fixture or experiment supports it. The source snapshot does not preserve a sequence of historical performance baselines.

### The engineering decision

Video and incident records have different requirements. A live overlay loses value as its frame ages. A saved incident needs a stable reference to the camera, time and evidence. Sightline sends those outputs down different paths, with separate checks for delivery and storage.

### A result you can reproduce

| 40 | 16 + 16 | 8 of 8 |
| --- | --- | --- |
| JPEG downloads verified across four simulated cameras | Batches received by the two clients before one disconnected | Flagged events found in SQLite with matching camera and frame IDs |

The remaining client received the next eight batches. All ten runs matched. The test used real relay code and scripted worker responses. It measures routing and persistence. GPU performance and detector accuracy require separate evaluation.

From `application/relay`, run `go test -v ../../docs/verification/relay_flow_test.go`.

> **Project context** · Sightline adapts an existing platform credited to Hexmon Technology. The [repository notices](../application/app/public/notices.html) list the changes and licenses. The illustration is AI-generated.

## 1. Adapt a camera connection for two consumers

A camera can supply two consumers with different requirements. A viewer can watch the live stream while the analysis path samples frames at its own cadence.

```mermaid
flowchart TD
    A[RTSP camera] --> B[Go node]
    B -->|WebSocket| C[Go relay]
    C -->|WebRTC| D[Live viewer]
    C -->|Frame IDs| E[TypeScript adapter]
    E -->|CBOR jobs| F[Bun engine]
    F --> G[Python worker]
    G -->|Result via engine| E
    E -->|Event| C
    C --> H[SQLite and snapshots]
    H --> I[Review API]
```

### Preserve a byte stream over a message transport

**Recorded intent.** A media library wants a normal TCP endpoint. The node already has an outbound WebSocket carrying control messages for multiple services. [Message encoding](../application/node/protocol.go#L219) uses CBOR. The relay opens a loopback port for a bridge, relays traffic in both directions and [retries short writes](../application/relay/bridge_tcp_proxy.go#L148). If forwarding stalls for five seconds, [the node connection handler](../application/relay/node_conn.go#L239) closes that bridge to avoid corrupting the stream.

**Design assessment.** A dedicated camera-facing media gateway could handle termination and transcoding. The in-process bridge instead works with the relay's existing registry and access paths. Sharing a producer can avoid another source connection when codecs match. H.265 conversion can require a second bridge and CPU time. A slow bridge can delay traffic on a shared connection. The [short-write tests](../application/relay/bridge_tcp_proxy_test.go) cover partial and zero-progress writes. [URL tests](../application/relay/sources/rtsp_test.go) cover escaping and invalid paths. No transcoding savings or browser compatibility percentage was measured.

### Follow one frame

1. **Connect the camera.** The node opens an outbound WebSocket to `/node/connect`. A relay-side TCP proxy gives the media library a local endpoint. Bridge IDs distinguish byte streams multiplexed over the node connection.
2. **Split the stream.** The relay negotiates WebRTC for live viewing. In the analysis path, FFmpeg produces JPEGs. The extractor registers each image by ID in memory and emits a batch of IDs tagged with the camera's `service_id`.
3. **Route the work.** The relay looks up agents assigned to the camera, groups them by worker ID and selects one connection per group. Two replicas of one detector share the load. Two different detectors can each receive the same frame reference.
4. **Run inference.** The adapter requests the selected JPEG over HTTP using its connection key. It encodes the job and image resource in CBOR, a binary message format. The Bun engine resolves the resource and dispatches the job to a Python worker of the requested type.
5. **Return evidence.** The adapter correlates the result by `job_id` and sends an event to the relay. Browser overlays and database writes have separate filters. A snapshot, when saved, has its own file path.

### Why send frame IDs first?

The relay avoids copying a JPEG into every control message. An adapter can skip stale work before downloading any bytes. The trade-off is a second request and a finite window in which the frame is available.

Sources · [Node transport](../application/node/ws_conn.go) · [TCP bridge](../application/relay/bridge_tcp_proxy.go) · [WebRTC](../application/relay/webrtc.go) · [Extractor](../application/relay/cv/frame_extractor.go) · [Adapter](../engine/src/relay_worker_adapter.ts) · [Job handler](../engine/src/handle_ws_message.ts)

## 2. Route work through a changing worker pool

A detector needs one replica to process each assigned batch, while another detector may independently need the same camera. [The relay](../application/relay/cv/worker_registry.go#L412) holds a read lock while selecting a target per worker group and advances an atomic pool counter. Pool membership changes trigger extractor reconciliation. [The engine](../engine/index.ts#L52) separately rotates among registered Python workers of the requested type.

**Design assessment.** Broadcasting to every replica duplicates inference. Choosing by queue depth could reflect heterogeneous GPUs, but needs fresh load signals. Round-robin balances dispatch count for comparable replicas. It provides no completion guarantee and can split process-local tracking state.

In the [relay experiment](verification/relay_flow_test.go), two clients register for the same protective equipment detector. One disconnects between rounds. The test checks where new work goes and queries the database for the exact event IDs expected.

### Experiment design

A temporary SQLite database holds one agent assigned to four camera IDs. Each of ten rounds publishes one single-frame batch per camera. Each client reads a WebSocket message, fetches the JPEG with its issued key, compares the bytes and returns a scripted result.

| Phase | Client A | Client B | Total |
| --- | ---: | ---: | ---: |
| Rounds 1–8, both connected | 16 | 16 | 32 |
| Rounds 9–10, after the pool reports one client | 8 | Offline | 8 |
| All rounds | 24 | 16 | 40 |

### What reached storage?

The test marks all four results in each of rounds 5 and 10 as violations. The other 32 contain only bounding boxes. The relay event bus received all 40 responses. SQLite contained exactly eight alerts, each with the expected camera and frame ID. The write counters recorded zero failures and zero queue drops.

### Reproduce the test

Run from the repository root with Go 1.24, a C compiler for SQLite, and local loopback access. The command needs no GPU, camera credentials or running services.

```sh
cd application/relay
go test -count=10 -timeout=90s -v ../../docs/verification/relay_flow_test.go
```

> **Scope of the result** · Ten independent runs matched. The test waits for the pool update before sending new work. It does not measure reconnection time, recover an interrupted job or exercise RTSP decoding, the Bun engine or a trained model.

Sources · [Experiment](verification/relay_flow_test.go) · [Worker registry](../application/relay/cv/worker_registry.go) · [Frame storage](../application/relay/cv/storage.go) · [Event writes](../application/relay/database.go)

The test measures new assignments after removal. In a separate simulated disconnect during an active job, the engine's [timeout path](../engine/index.ts#L90) removed the callback without releasing the file. The [adapter watchdog](../engine/src/relay_worker_adapter.ts#L248) can retry independently. Completing an attempt and completing a logical job are separate responsibilities.

## 3. Spend inference time on recent frames

The camera rate, relay batch size and adapter selection limit all affect coverage. Counting frames at the camera alone can overstate how often the model sees an image.

**Recorded intent.** The [adapter](../engine/src/relay_worker_adapter.ts#L858) prefers recent images and skips full in-flight slots for detection work. Sending IDs first avoids downloading unselected frames.

**Design assessment.** Processing every frame in FIFO order preserves coverage only while workers keep up. An unbounded backlog can show an old observation as if it were current. The selected strategy sacrifices temporal coverage to control backlog. For a full ten-frame batch with one selected image, the [selection logic](../engine/src/relay_worker_adapter.ts#L858) picks the last frame. The [batch parser tests](../application/relay/cv/frame_extractor_test.go) cover video payload framing. Real detector coverage still requires labeled clips.

### A capacity calculation

Assume four cameras each deliver 15 accepted JPEGs per second to one detector. Full batches arrive regularly. The adapter takes the newest image from each batch, and no throttling, retries or drops occur.

| Relay batch size | Oldest frame waits | Jobs per camera per second | Jobs per second across four cameras |
| ---: | ---: | ---: | ---: |
| 10 frames | 600 ms | 1.5 | 6 |
| 5 frames | 267 ms | 3 | 12 |
| 1 frame | 0 ms | 15 | 60 |

With ten frames, the first waits nine intervals, or `9 / 15 = 0.6 s`. The adapter selects the newest image by default, just as the batch fills. A brief action between selected frames can go unseen.

### Where pressure builds

- **Capture.** A positive per-camera `processing_fps` takes priority over the relay interval. The extractor also checks partial batches every 500 ms against a wait threshold of batch size × extraction interval.
- **Adapter.** With the Compose PPE settings, four jobs can be in flight. The adapter can skip a batch when all slots are occupied and discard stale queued work for the same camera and agent.
- **Engine.** The distributor groups work by type. A full batch flushes immediately. Each new arrival resets the partial-batch timer, so the timer alone cannot guarantee a maximum end-to-end delay.

### Memory cost of skipped frames

At 60 accepted frames per second, 120 seconds of unexpired frames would hold 7,200 JPEGs. Assuming 80 KiB per image, that is about 563 MiB before metadata. Early eviction lowers the total, while the gap between cleanup passes can raise it.

> **Tuning decision** · For a short-lived hazard, try smaller batches first. Measure missed incidents, frame age at inference and queue drops together. The table estimates demand under the stated assumptions.

Sources · [Camera rate](../application/relay/camera_table.go) · [Relay](../application/relay/relay.go) · [Batching](../application/relay/cv/frame_extractor.go) · [Adapter limits](../engine/src/relay_worker_adapter.ts) · [Engine scheduler](../engine/index.ts) · [Compose](../docker-compose.yml)

## 4. Associate protective equipment with the right person

The Python worker runs a YOLO detector for people and personal protective equipment (PPE). When two workers stand close together, a label near one person's head can fall inside both expanded boxes.

![Illustrative warehouse scene with two people](../application/app/public/marketing/shots/warehouse-aisle.jpg)

### Worked example with synthetic coordinates

The Python worker expands each person box by 25% of its width and height on each side. It checks whether the equipment box's center falls inside. When multiple people qualify, the closest center wins using Manhattan distance, the sum of the absolute horizontal and vertical differences.

| Candidate | Person center | Equipment center | Distance in pixels |
| --- | --- | --- | ---: |
| Track A | (120, 160) | (142, 88) | 22 + 72 = 94 |
| Track B | (180, 160) | (142, 88) | 38 + 72 = 110 |

Assuming both expanded boxes contain the point, the worker assigns it to track A. The coordinates are illustrative and independent of the AI-generated scene.

### What if no person matches?

With person association enabled, the fallback can retain up to two strong missing-equipment labels if no associated violation exists. The confidence threshold is 0.60 when people are detected and 0.55 otherwise. An alert can therefore describe the scene even when the system cannot attribute it to a track.

### Why worker placement matters

When tracking is available, ByteTrack keeps state per camera inside a Python process. Sending successive frames to different replicas can fragment a track. Before scaling out, replay one continuous walk and compare track changes with round-robin routing and with a fixed worker per camera.

**Design assessment.** Intersection-over-union alone can penalize a tiny helmet inside a large person box. Testing containment addresses the scale mismatch, but the nearest center can belong to a different person. The nested scan compares at most people × equipment candidates per image. The [tracker](../engine/py/tracker.py) uses a different operation, matching tracked results to detections by overlap. Test empty, overlapping, boundary and occlusion cases separately. The [PPE regression fixture](../engine/py/test/test_worker_ppe_regression.py) covers image annotation. The worked example is not a measured accuracy improvement.

> **Review rule** · Keep the source frame available to the operator. A nearby box can associate gear with the wrong person during overlap. Evaluate assignment errors separately from missed detections, especially in crowded aisles.

Sources · [PPE association](../engine/py/worker_ppe.py#L619) · [Fallback](../engine/py/worker_ppe.py#L1294) · [Tracking](../engine/py/tracker.py) · [Demo image provenance](demo-images.md)

## 5. Separate live overlays from saved alerts

A browser can display a bounding box while a camera is live. Later investigation depends on which records survived filtering, reached storage and still point to available snapshots.

### Three records with different lifetimes

| Record | How it is created | What a reviewer can recover |
| --- | --- | --- |
| Frame | The extractor stores JPEG bytes in the relay's memory by frame ID. | A worker can read it while its read allowance and lifetime permit. |
| Event | The worker registry filters metadata and queues qualifying records for `agent_events`. | The event ID, agent, timestamp, structured result and available evidence references. |
| Sighting | The timeline associates person observations with camera, event and track identifiers. | A sequence of observations that a reviewer can correct, merge or split. |

**Recorded intent.** [Persistence rules](../application/relay/cv/worker_registry.go#L279) avoid filling history with ordinary boxes. [Browser delivery](../application/relay/relay.go#L413) has separate rules. The replay yielded 40 responses and 8 stored events by design. [Filter tests](../application/relay/cv/worker_registry_persist_test.go) and [broadcast tests](../application/relay/event_filters_test.go) exercise the two decisions.

**Design assessment.** Writing every result synchronously would link SQLite delays to live message reception. A bounded asynchronous channel isolates short pauses but can overflow. The [held-writer test](verification/pressure_test.go) reproduced 43 dropped writes out of 300 under an intentional stall. A recoverable event log would require idempotent consumers, finite disk budgets and acknowledgments. The existing code still needs that delivery contract.

## 6. Rebuild a timeline without multiplying sightings

With stable identifiers, a sighting key combines event, global person and track. Reprocessing `evt7:person4:2` updates the existing sighting. A different track can produce another row from the same image. If the event ID is absent, the fallback uses a timestamp. Replays with different timestamps can then diverge.

A [unique index](../application/relay/database.go#L571) and [conditional upsert](../application/relay/timeline.go#L68) retain useful nonempty fields and stronger confidence on key collisions. A second index orders sightings by global identity and time. [Tests](../application/relay/timeline_test.go) exercise duplicate ingestion, corrections and migration of older layouts.

**Design assessment.** Simply appending observations makes backfill cheap to implement but can inflate visit counts. Rebuilding from scratch risks losing review state. Keyed updates require stable identifiers and additional index maintenance. They cover sightings, not exactly-once delivery of raw events. On 20,000 synthetic rows, the [same ordered ID lookup](benchmarks/README.md#timeline-lookup) took 30.3 µs with the existing index and 1,136.7 µs with a forced scan. Time order remains sensitive to when inference results reach the relay.

## 7. Answer event and document questions differently

- **“What happened at the dock yesterday?”** The relay interprets date, time zone and camera filters. For event questions it builds a deterministic answer from matching timeline evidence or event records. A model outage need not interrupt this path.
- **“What does the loading procedure require?”** For document or mixed questions, the knowledge store combines available full-text, vector and lexical rankings by reciprocal rank. A running language service can use the retrieved context. The relay can fall back to a deterministic response.

**Recorded intent.** The [query handler](../application/relay/query_http.go#L421) separates deterministic event answers from knowledge synthesis. An unavailable reranker falls back to the ranked list. [Routing tests](../application/relay/query_http_test.go) cover dates, cameras, intent and weak answer handling.

**Design assessment.** Asking a language model to compute every time window makes filtering harder to verify. Keyword-only lookup can miss paraphrases. [Rank fusion](../application/relay/rag_kb.go#L495) adds search signals without assuming their raw scales match. The [four-question fixture](../application/relay/testdata/rag_eval_smoke.json) retrieved the expected evidence across three runs. It exercises deterministic answers, not generated prose. Ambiguous scope and incomplete evidence still require review.

> **Evidence boundary** · The query handler limits context to 10 event records and 30 timeline moments. An answer is a summary of selected evidence. For a complete incident count, query the underlying records using explicit filters.

Sources · [Event filters](../application/relay/cv/worker_registry.go) · [Timeline keys](../application/relay/timeline.go#L150) · [Query routing](../application/relay/query_http.go#L421) · [Knowledge retrieval](../application/relay/rag_kb.go)

### Example query request

```http
POST /query HTTP/1.1
Content-Type: application/json

{"question":"What happened at the dock?","date":"2026-12-22",
 "timezone":"Asia/Kolkata","include_timeline":true}
```

This example shows the [request fields](../application/relay/query_http.go#L22). Send a bearer token with real requests. The response includes `answer`, `confidence` and `relevant_events`. Depending on the request, it may also include `timeline_evidence`, `sources` and a `trace_id` for debugging.

## 8. Keep saved worker assignments usable after a rename

Changing a worker's name can silently stop inference. A saved agent can still appear in the database while its worker ID points to a pool with no active connection. The migration needs to work both when a user reads an agent and when the relay rebuilds its in-memory routing table.

### A compatibility change in this edition

The relay normalizes recognized older worker IDs on read. It maps the former object detector alias to `sightline/person_detection`, keeps custom detector suffixes and leaves third-party IDs untouched. The adapter submits jobs under the separate engine type `object_detection`.

| Boundary | Identifier or message | Why it matters |
| --- | --- | --- |
| Camera to relay | `service_id` | Selects the agents assigned to this camera. |
| Relay to adapter | `worker_id` and `frames[]` | Selects a pool and lists the images available to download. |
| Adapter to engine | `worker_type` and `job_id` | Picks an inference implementation and correlates its response. |
| Relay to review API | `event_id` and `snapshot_path` | Lets an investigator follow a stored event to available evidence. |

The seven-case compatibility test reads agents individually, lists the workspace and rebuilds the registry from SQLite. It also checks that the camera still has all its assignments. Checking only the list endpoint would miss a startup routing failure.

**Recorded intent.** [The mapping](../application/relay/agent_table.go#L53) explicitly limits rewrites to known names. A separate [migration test](../application/relay/legacy_face_agent_migration_test.go) checks how older face-only assignments merge into person detection.

**Design assessment.** A bulk database rewrite would simplify later reads but couples the upgrade to a successful migration. On-read compatibility preserves existing rows and adds responsibility to every loader. The test covers seven mappings. It cannot guarantee that old external adapters register under the new ID. Update adapters and verify pool membership as part of the release.

Sources · [ID mapping](../application/relay/agent_table.go) · [Registry load](../application/relay/agent_registry.go) · [Seven cases](../application/relay/worker_namespace_test.go)

## Deployment and failure handling

The Compose configuration separates core services from optional inference. Use the [deployment guide](../DOCKER_COMPOSE_GUIDE.md) for prerequisites and the current state of container integration. Endpoint readiness alone cannot confirm camera or model availability.

### Service boundaries

| Compose profile | Components | First check |
| --- | --- | --- |
| `core` | Go relay, dashboard and Bun engine | Check the API on 8020, worker and node connections on 9020, and engine `/version` on 5000. |
| `cv` | Adapters and Python vision workers | Confirm the expected pool has a connection and its engine type has a worker. |
| `llm` | Local language service | Check `/health` on 5003 and try a document question with a known source. |

### Diagnosing three failure modes

1. **Video plays, but alerts stop.** Check the camera assignment, then the agent's normalized pool ID. Inspect `GET /system/workers` and compare worker connections, queue fill and drop counters before increasing replica counts.
2. **An overlay appears without a saved event.** Check whether the result qualified for persistence. If it did, inspect `metrics.event_persist` and the snapshot upload counters. The relay's 256-entry database queue can drop writes when full.
3. **Memory grows with camera count.** Frames have six reads by default. The relay removes a frame at the last read or during a cleanup pass once it exceeds 120 seconds. The default sweep runs every 60 seconds. Frames that adapters skip can therefore occupy memory long after inference has moved on.

### Before a production rollout

Keep the worker listener on a private network. Use deployment-specific secrets, review access to camera footage and verify snapshot retention. The relay shares some agent and event queries across a workspace. Separate deployments or explicit tenant authorization are necessary before using those paths across independent customers.

> **Recovery check** · Back up both the database and snapshot files. Restore them into an isolated instance, load a known incident and verify that its image still opens. A database row alone cannot restore a missing JPEG.

Sources · [Compose](../docker-compose.yml) · [Worker metrics](../application/relay/system_api.go) · [Frame lifetime](../application/relay/cv/storage.go) · [Shared queries](../application/relay/database.go#L1117) · [Snapshots](../application/relay/cv/snapshot_manager.go)

## Verification and next measurements

The checks ran on macOS ARM64 on 23 December 2026 with Go 1.24.13, Bun 1.3.5 and Python 3.12.12. Go counts cover top-level tests and exclude the relay experiment.

### Checks completed

| Component | Result | Coverage |
| --- | ---: | --- |
| Go camera node | 26 passed | Framing, concurrent writes and large messages |
| Go relay | 150 passed | Assignment, routing, timeline replay, queries and storage |
| Bun engine | 16 passed | Adapter metadata, job options and parsing |
| Python query worker | 6 passed | Warm-up, answer cleanup and fallback behavior |
| Relay experiment | 10 of 10 | Disconnect, JPEG content and stored event IDs |
| Packaging | Passed | Dashboard and engine built, both Compose files parsed |

### Run the core checks

```sh
(cd application/node && go test -count=1 ./...)
(cd application/relay && go test -count=1 ./...)
(cd engine && bun test ./src)
(cd engine/py && uv run python -m unittest discover -s test \
  -p 'test_worker_query_llm_regression.py')
```

The Python check used a minimal FastAPI environment. The command uses the repository environment. See the [test matrix](benchmarks/README.md#test-matrix) for the minimal environment.

### Next measurements

- **Latency.** Carry capture time into event records. Report median and p95 time to a stored alert alongside input drops by camera, detector and batch size.
- **Detection quality.** Replay labeled clips across lighting and crowd conditions. Count missed incidents, false alerts per camera-hour and equipment assignment errors.
- **Recovery.** Interrupt a worker during a job and restart the relay under load. Reconcile frame, event and snapshot IDs to find loss or duplication.

> **Limits** · These checks establish local behavior. Live multi-camera GPU capacity, field accuracy and production uptime remain unmeasured.

Sources · [Verification test](verification/relay_flow_test.go) · [Architecture reference](../SIGHTLINE_ARCHITECTURE.md) · [Original work and licenses](../application/app/public/notices.html)
