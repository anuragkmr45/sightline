# Security, reliability and recovery

[System](system.md) · [Running Sightline](../../DOCKER_COMPOSE_GUIDE.md) · [Failure tests](../benchmarks/README.md) · [Priority fixes](roadmap.md)

**Deployment assumption** · One organization, one trusted workspace and a private camera and worker network. The design combines media access, identity records, stored evidence and process controls. A valid browser login alone is an insufficient boundary between unrelated organizations.

## Where trust changes

```mermaid
flowchart TD
    U[Operator browser] -->|Login and signed session| A[Relay API and live events]
    N[Authorized site node] -->|Camera services| W[Node and worker listener]
    X[Adapter] -->|Register and fetch frames| W
    X -->|Job| E[Bun engine]
    P[Python worker] -->|Register with shared secret| E
    A --> D[(Workspace database)]
    W --> D
    W --> S[Snapshot directory]
    A --> S
```

The diagram shows logical access. The two relay listeners share one process. The following distinguishes implemented checks from deployment requirements.

| Boundary | Implemented behavior | Operator action |
| --- | --- | --- |
| Operator session | [bcrypt password checks](../../application/relay/auth.go), [HS256 tokens with 24-hour expiry](../../application/relay/jwt.go), [registration-time checks](../../application/relay/client_events.go#L166) | Use a unique signing secret. Disable public signup after provisioning. Keep `DEV_IMPERSONATE` empty. |
| Session lifetime | [Client storage](../../application/app/src/shared.tsx) uses local storage. [Request authentication](../../application/relay/authorize_http.go#L125) also accepts a query token. [Logout](../../application/relay/auth_http.go#L154) returns success without a server revocation list. | Use HTTPS and WSS, restrict browser origins and scripts, redact URLs and headers from logs, and close sessions when removing access. |
| Workspace | Some [history queries](../../application/relay/database_events_shared_query_test.go) are shared. [Live broadcasts](../../application/relay/client_events.go#L495) iterate through connected clients. Some timeline operations take a user ID. | Separate deployments for separate trust domains. Do not assume role-based administration, per-camera authorization or tenant isolation. |
| Camera node | [Authorization](../../application/relay/authorize_http.go) associates a node with an owner and token. A local process can bridge configured services. | Protect node files and the service list. Permit access only to approved camera addresses and the relay. |
| Inference | [Frame downloads](../../application/relay/cv/storage.go) validate a connection key in `X-Worker-Key`. [Python registration](../../engine/src/handle_ws_message.ts) compares the engine secret. | Restrict registration, resource and engine traffic to trusted processes. A key issued at registration identifies a connection. It does not attest the machine. |
| Internal actions | [Snapshot upload](../../application/relay/http_api.go#L1521) accepts a body and writes a file. [Worker routes](../../application/relay/ws_server.go) and some CV operations have different checks from the browser API. | Block public access to internal routes on both listeners. Apply authentication, body limits and rate controls at ingress. Keep process control private. |

Use the OWASP guides on [authorization](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html), [WebSocket origins, sessions and limits](https://cheatsheetseries.owasp.org/cheatsheets/WebSocket_Security_Cheat_Sheet.html) and [browser storage](https://cheatsheetseries.owasp.org/cheatsheets/HTML5_Security_Cheat_Sheet.html) to review an ingress design. Those controls are recommendations. They have not been verified on a deployed site.

### Privacy and network dependencies

- Review permission to capture, identify, retain and export images before connecting real cameras. Minimize retained snapshots and identity profiles. Limit exports to approved staff. Protect database files, backups and disks with host access controls and encryption.
- A similarity score is a candidate match. Inspect the images and timestamps, record corrections and require human review before acting. An evidence manifest can hash available files. A manifest alone cannot enforce retention, guarantee a complete chain of custody or recover missing bytes.
- Review [ICE configuration](../../application/relay/config.go) and the [browser peer connection](../../application/app/src/components/WebRTCStream.tsx) separately. Account for STUN, TURN, public URLs, model downloads and optional [PostHog initialization](../../application/app/src/lib/posthog.ts). Test with egress denied before committing to an offline installation.
- Keep camera URLs, credentials, tokens, face data, prompts, logs and model-access keys out of screenshots and Git. Use synthetic IDs in traces. Never package real recordings with an issue.

## Delivery semantics

**Live playback** can continue while a detector is offline. A client with a full send buffer can miss updates. On reconnect, request history and check the last stored event. The [bridge](../../application/relay/node_conn.go#L239) closes a stalled stream to preserve framing.

**Frame delivery** favors freshness. Cache entries have finite reads and age. [Adapter timeout handling](../../engine/src/relay_worker_adapter.ts#L255) can retry pending work. The [engine](../../engine/index.ts#L91) has a separate callback timeout. A timeout removes a waiter without proving that computation stopped or every associated file was deleted. Routing the next batch after a disconnect does not recover all previous work.

**Event delivery** separates transient overlays from alerts eligible for storage. The live path can show a result while storage is still pending. The [writer](../../application/relay/cv/worker_registry.go) has room for 256 queued requests in addition to an active write. In [three controlled stalls](../benchmarks/README.md#when-storage-stops-draining), 300 qualifying results reached the bus, 257 reached SQLite through the paused writer and 43 overflowed each time. A zero SQL error count can coexist with lost events.

**Evidence delivery** adds another boundary. An event row can outlive a failed image upload, and a worker-local filename may be meaningless to the relay. Verify retrieval through the authenticated snapshot route. The [age-based cleanup helper](../../application/relay/cv/snapshot_manager.go#L53) does not check timeline locks. The seven-day configuration does not establish a scheduled deletion policy. Confirm retention and locked-item behavior independently.

## What to watch

The general monitoring categories follow [Google SRE's four signals](https://sre.google/sre-book/monitoring-distributed-systems/). The relay exposes part of the evidence in [GET /system/workers](../../application/relay/system_api.go#L248). Compare counter changes over an interval and account for process restarts.

| Symptom | First evidence | Follow-up |
| --- | --- | --- |
| UI opens, no video | Node registration, announced service and SDP response | Confirm the approved source works locally, inspect ICE and codec choice |
| Video plays, no alerts | Camera assignment, pool connections, engine worker type and frame age | Trace one known input through selection and response. Separate skipped work from failed work |
| Live event missing from history | `metrics.event_persist.success`, `failure` and `dropped` | Compare qualifying IDs with stored rows and check SQLite contention, free space and backlog |
| Saved event missing an image | `metrics.snapshot_upload`, stored path and actual file | Verify resource access on both sides of the adapter and fetch the image as the reviewer |
| Identity jumps between cameras | `metrics.identity_resolve`, local track IDs and event times | Review the images, split false matches and measure fragmentation per camera |
| Service repeatedly restarts | [Managed child state](../../application/relay/process_manager.go), exits and restart policy | Check ownership of supervision, model memory and missing dependencies before adding replicas |

A successful `/flags` or engine `/version` response only proves that handler responded. Add a synthetic camera-to-history probe, stage timings and a missing-image counter before setting availability objectives.

## Backup and restore

This is a recommended recovery drill. A full restore has not been timed.

1. Record the running revision, compatible model versions and deployment settings. Choose a known event with an accessible snapshot and a case with a manifest. Record their IDs and the image digest privately.
2. Quiesce writers, stop the relay cleanly and confirm it is stopped. Copy the entire `APP_DIR` or corresponding named volume, including the database directory, any WAL sidecars, snapshots, models and managed node files. Secure standalone node configuration and deployment secrets separately.
3. For an online database backup, evaluate the [SQLite backup API](https://www.sqlite.org/backup.html). [WAL files](https://www.sqlite.org/wal.html) may contain committed changes. Coordinate snapshot copying at the same point in time. A database-only backup cannot restore image files.
4. Restore into an isolated new location with matching versions. Keep external cameras and workers disconnected. Check `PRAGMA integrity_check`, saved assignments, sign-in, case membership, manifest references and the known image digest. Reconnect a test camera and confirm one new stored alert.
5. Record recovery time, lost or duplicated IDs and absent files. Before an upgrade keep a protected pre-migration copy. On failure, stop writers, restore the matching application **and** data snapshot together and reconcile later writes before reopening access.
