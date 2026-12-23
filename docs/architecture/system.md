# System architecture

[Product](../../README.md) · [Engineering cases](../Sightline_Engineering_Case_Study.md) · [Measurements](../benchmarks/README.md) · [Operating boundaries](security-and-reliability.md)

Sightline connects a camera network to a browser and a set of analysis workers. The relay is the point where a camera, its assigned detectors and its review history meet. The viewer can request live video independently of the rate at which detection jobs run.

![Camera data branches at the relay into WebRTC video and sampled image analysis](../assets/frame-path.svg)

## Process map

| Component | Owns | Code to start with |
| --- | --- | --- |
| Site node | Service announcements, camera connections, bridge IDs and reconnect attempts | [CLI](../../application/node/cmd/sightline/main.go), [client](../../application/node/client.go) |
| Relay | API, live sessions, frame cache, assignment registry, event writes, identity state and operator actions | [Startup](../../application/relay/cmd/relay/main.go), [runtime](../../application/relay/relay.go) |
| Adapter | A relay pool connection, frame selection, fetching, pending IDs and retries | [TypeScript adapter](../../engine/src/relay_worker_adapter.ts) |
| Engine | Worker selection, batching, temporary files and response callbacks | [Bun entry point](../../engine/index.ts), [message handler](../../engine/src/handle_ws_message.ts) |
| Workers | Model loading, per-camera tracking, inference and optional text processing | [Python protocol](../../engine/py/ws_client_handler.py), [PPE](../../engine/py/worker_ppe.py), [objects](../../engine/py/worker_object_detection.py) |
| Browser | Session state, player lifecycle, overlays, filters, selected evidence and review controls | [App](../../application/app/src/App.tsx), [workspace](../../application/app/src/components/Main.tsx), [client state](../../application/app/src/shared.tsx) |

The [Compose file](../../docker-compose.yml) runs the relay, dashboard and engine as separate services. The node can live on the camera side of the network. The [native process manager](../../application/relay/process_manager.go) can also launch local programs when given a source tree and the required tools. Treat these as different deployment modes.

## 1. From camera to live tile

1. A node opens an outbound connection to `/node/connect`. Its [CBOR protocol](../../application/node/protocol.go) distinguishes registration, announcements and bridge control from binary data. Bridge IDs separate camera streams on the connection. The relay maintains [node state](../../application/relay/node_conn.go) and a [service registry](../../application/relay/services.go).
2. The [stream manager](../../application/relay/realtime/stream_manager.go) can start a producer on announcement. To feed a media client that expects TCP, the relay opens a [loopback proxy](../../application/relay/bridge_tcp_proxy.go) on an ephemeral port. It forwards bytes both ways. [RTSP URL construction](../../application/relay/sources/rtsp.go) retains the camera path and query.
3. The browser sends an SDP offer via [the node-specific endpoint](../../application/app/src/components/WebRTCStream.tsx#L95). The [session manager](../../application/relay/webrtc.go#L102) examines codecs and can reuse a compatible producer. With an H.265-only source and an H.264-capable viewer lacking H.265 support, it can open another bridge and [transcode through FFmpeg](../../application/relay/sources/ffmpeg_transcoder.go).
4. The player receives a WebRTC track. [VideoTile](../../application/app/src/components/VideoTile.tsx) tracks layout with a resize observer and updates transient boxes using separate browser events. A box is a detection overlay. It is not a guarantee of frame-accurate video annotation or a saved incident.

**Protocol context** · [RTSP](https://www.rfc-editor.org/rfc/rfc7826.html) describes stream control. [WebRTC](https://www.rfc-editor.org/rfc/rfc8825.html) covers browser media negotiation and transport. These references explain the separate roles. They do not establish conformance to a specific camera profile.

## 2. From a frame to an incident

The following sequence shows the successful detection path with one assigned worker. Browser delivery and durable storage can complete independently.

```mermaid
sequenceDiagram
    participant R as Go relay
    participant A as Adapter
    participant E as Bun engine
    participant W as Python worker
    R->>A: Batch of frame IDs and agents
    A->>R: Fetch selected JPEG by ID
    R-->>A: JPEG bytes
    A->>E: CBOR job and image resource
    E->>W: Job ID and local image path
    W-->>E: Detections and optional image path
    E-->>A: Response correlated by job ID
    opt Worker supplied a snapshot
        A->>R: Upload image bytes
        R-->>A: Relative snapshot reference
    end
    A->>R: Event with camera and frame IDs
    par Live delivery
        R->>R: Apply browser event filters
    and History
        R->>R: Queue qualifying database writes
    end
```

**Sampling.** The [extractor](../../application/relay/cv/frame_extractor.go) packages encoded video into MPEG-TS for FFmpeg. It requests JPEG output at a configured rate and registers each accepted image by UUID. A batch carries IDs and hints such as camera name and sampling rate. A full batch is emitted immediately. A timer also checks partially filled batches.

**Two decisions select the worker.** The [relay registry](../../application/relay/cv/worker_registry.go#L412) groups assigned agents by worker ID and rotates among connections in each pool. The [engine dispatcher](../../engine/index.ts#L45) separately selects a registered Python worker by type. Multiple adapter connections do not imply the same number of loaded models. Both layers need observability.

**Ownership changes at each boundary.**

| Identifier | Meaning | Lifetime |
| --- | --- | --- |
| `service_id` | Camera service used to look up assignments | Camera configuration |
| `worker_id` | Relay pool such as `sightline/person_detection` | Agent assignment |
| `worker_type` | Engine implementation such as `object_detection` | Worker registration |
| `frame_id` | A JPEG in the [relay cache](../../application/relay/cv/storage.go) | Remaining reads and age |
| `job_id` | Correlates an engine response with adapter work | Pending request and retry logic |
| `event_id` | Stored event reference, supplied or generated | Event history |
| `snapshot_path` | Relative path returned by the relay on upload | Separate file lifetime |

The engine writes a resource to a [tenant-specific temporary directory](../../engine/appdir.ts). A Python worker must be able to open that path. A worker-produced image must also be accessible to its adapter. A WebSocket connection alone does not provide file sharing. See the [deployment requirements](../../DOCKER_COMPOSE_GUIDE.md#container-integration).

## 3. From an event to a case

The browser [loads flags and authentication state](../../application/app/src/App.tsx) before showing the workspace. Solid signals hold user, navigation and data state. [Main](../../application/app/src/components/Main.tsx) lazy-loads tabs. The [shared client](../../application/app/src/shared.tsx#L827) dispatches live overlay and event messages to different subscribers, with a reconnect timer. [Investigate](../../application/app/src/components/tabs/TabMoments.tsx) can load history by date and apply camera, severity and text filters.

**Keeping the review view current.** [Timeline subscriptions](../../application/app/src/components/tabs/TabTimeline.tsx#L296) refresh the selected identity when live follow is enabled and a matching event arrives. Separate reactive timers delay identity searches by 180 ms and journey loads by 120 ms. Cleanup cancels pending timers and unsubscribes on unmount. A memoized map groups moments into camera lanes. These are UI scheduling choices. Network latency and overlapping requests need separate measurement.

The [person identity service](../../application/relay/person_identity_service.go#L269) can associate a local track with an existing person or a provisional identity. It compares compatible prototypes using cosine similarity with matching rules. A sighting can also be reconstructed from identity-bearing events by [backfill](../../application/relay/timeline.go#L1861).

```mermaid
flowchart TD
    E[Stored event] -->|Identity metadata| S[Person sighting]
    S --> J[Ordered journey]
    J --> R{Operator review}
    R -->|Correct| C[Pin to case]
    R -->|Mismatch| M[Flag or split sightings]
    M --> J
    C --> X[Export manifest]
    C --> L[Evidence lock record]
```

[Timeline](../../application/app/src/components/tabs/TabTimeline.tsx) supports correction, review and case actions. [Journey logic](../../application/relay/timeline.go) derives gaps, dwell information and potential next cameras. A predicted transition is an inference. A case manifest can include rows, notes and [hashes of available images](../../application/relay/timeline_http.go#L631). A manifest is a description of evidence, not an archive of video. A recorded lock still needs enforcement by cleanup.

## 4. From a question to an answer

Consider the illustrative question “What happened at the receiving bay yesterday?”

1. [POST /query](../../application/relay/query_http.go#L207) receives the question, optional timezone, date and scope. The handler identifies target cameras, people, date ranges and intent.
2. Event and timeline requests can be answered with deterministic summaries. The candidate event query can fetch up to 500 rows. Answer context is narrowed to at most 10 events and 30 moments. Use explicit history queries for counts.
3. A procedure question can invoke [knowledge search](../../application/relay/rag_kb.go#L438). Available full-text, vector and lexical matches contribute reciprocal ranks. The rank contribution is `1 / (60 + rank)`. An optional [language service](../../engine/py/worker_query_llm.py) can synthesize retrieved material. The relay includes fallback and weak-answer handling.
4. The response can include relevant events, timeline evidence, document sources and a trace ID. [Chat persistence](../../application/relay/query_chat.go) and feedback support follow-up review. Inspect [retrieval examples and evaluation](intelligence.md) before using a summary as evidence.

## Persistence and upgrades

The [database initializer](../../application/relay/database.go) creates tables and indexes, checks older layouts and uses SQLite for the default local path. Network-style DSNs have a separate driver branch. This review tested only the local path.

- **Configuration.** Node, camera, agent and assignment records restore routing. [Camera assignment changes](../../application/relay/camera_table.go#L192) use transactions. [Compatibility mapping](../../application/relay/agent_table.go#L53) resolves known historical pool names on read.
- **History.** Events contain structured data and metadata. [Sightings](../../application/relay/timeline.go#L68) are separate rows with a unique deduplication key. Case items, review actions, topology and locks support later investigation.
- **Knowledge.** [Indexing](../../application/relay/rag_kb.go#L158) uses a checksum, a write mutex and a transaction for document and chunk changes. This consistency boundary does not extend to event and snapshot delivery.
- **Migration checks.** The [timeline tests](../../application/relay/timeline_test.go) create older schema shapes and exercise upgrades. The [legacy agent tests](../../application/relay/legacy_face_agent_migration_test.go) cover assignment migration. Back up the complete workspace before upgrades.

### When SQLite is busy

The [connection setup](../../application/relay/database.go#L111) defaults to one open and one idle connection. The configured maximum is clamped to 1–32. It requests write-ahead logging and applies a busy timeout. The [write helper](../../application/relay/database.go#L604) holds a mutex and retries recognized lock errors for up to 12 attempts, starting at 50 ms and doubling the sleep while it is below a second. Other errors return immediately.

This policy protects callers using the helper from concurrent write attempts inside the process. It also leaves later writes waiting behind a slow operation. The [stalled writer](../benchmarks/README.md#when-storage-stops-draining) isolates channel capacity independently of SQLite's lock behavior. A concurrent read/write benchmark would be needed to justify increasing the connection count.

## Further references

The [long-form architecture reference](../../SIGHTLINE_ARCHITECTURE.md), [node protocol](../../application/docs/SIGHTLINE_NODE_RELAY_PROTOCOL.md), [bridge notes](../../application/docs/BRIDGE_PROXY.md), [client messages](../../application/docs/CLIENT_PROTOCOL.md) and [engine protocol](../../engine/ORB_WORKER_PROTOCOL.md) contain historical design detail. Use the linked handlers and [API map](../../application/relay/README.md) for current behavior. [Worker federation](../../application/docs/FEDERATED_WORKERS.md) and [retrieval design](../../application/docs/RAG.md) include design directions beyond the measured local setup. The [earlier timeline plan](../timeline-plan.md) records intended review workflows.
