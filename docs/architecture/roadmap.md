# Engineering roadmap

[Overview](../../README.md) · [Current architecture](system.md) · [Benchmarks](../benchmarks/README.md) · [Model evaluation](intelligence.md)

**First release gate** · On a clean machine, provision one operator, connect a test camera, receive a known alert, restart the services and retrieve the same event and image. Check the image digest. Repeat with a delayed worker and a blocked writer.

The first eight items link to the existing issue tracker. The additional access, operations and research items are proposals. All acceptance tests below describe **future gates**, including any numerical targets. They are separate from [recorded results](../benchmarks/results.json).

| Priority | Decision before advancing |
| --- | --- |
| P0 | Can an operator get a durable first alert without development privileges? |
| P1 | Can that operator trust the order, coverage and survival of the evidence? |
| P2 | Can the team detect regressions and grow the workload without losing context? |
| P3 | Can optional automation reduce review effort without hiding evidence? |

## P0 — First use and durable evidence

### [1 · A relay image that handles media](https://github.com/anuragkmr45/sightline/issues/1)

**Gap and impact.** The [image](../../application/relay/Dockerfile) disables CGO, fixes the build architecture and omits FFmpeg in the runtime. An image build alone cannot demonstrate SQLite startup, CPU compatibility or frame extraction.

**Change.** Use a CGO-capable target build with compatible runtime libraries and FFmpeg. Reuse the [relay entry point](../../application/relay/cmd/relay/main.go) and [test source](../../application/demo.sh). Check image size, supported CPU architectures, codec availability and dependency updates.

**Gate and rollout.** Build on each declared target. On an empty volume, open SQLite, read flags, extract a known JPEG and reopen the row after restart. Log cold start time. Promote a tested image digest on one lab host first. Keep the prior native path and a pre-upgrade data copy for rollback.

### [2 · First operator and camera](https://github.com/anuragkmr45/sightline/issues/2)

**Gap and impact.** Registration is closed by default. The [managed launch path](../../application/relay/process_manager.go) needs a local project environment. A new operator can reach the sign-in screen without a workable path to the first stream.

**Change.** Provide a one-use, expiring bootstrap command backed by a transaction in the [auth store](../../application/relay/auth.go). Distinguish externally managed nodes from locally launched ones. Reuse [node approval](../../application/relay/authorize_http.go). Require the P0 image and a private node network. Guard simultaneous setup and stale invitations.

**Gate and rollout.** From empty data, provision one account, reject a second use and authorize a test-pattern node without impersonation. Record time to first picture. Test clean and existing volumes separately. Gate setup on an empty installation and disable the bootstrap route on rollback.

### [3 · Complete the model and evidence round trip](https://github.com/anuragkmr45/sightline/issues/3)

**Gap and impact.** [Compose](../../docker-compose.yml) does not supply the same secret to both ends of Python registration. A [job resource](../../engine/src/handle_ws_message.ts#L226) or [snapshot](../../engine/src/relay_worker_adapter.ts#L1134) can refer to a file on another host. A healthy worker process may produce no retrievable evidence.

**Change.** Validate secrets at startup. In the single-host lab, mount a private resource volume consistently and define cleanup ownership. For separate hosts introduce scoped, expiring object references and content digests. Reuse the adapter upload and [snapshot manager](../../application/relay/cv/snapshot_manager.go). Record missing evidence explicitly. Bound image size and lifetime.

**Gate and rollout.** On separate containers register one real worker, round-trip a known image, verify its digest as an operator and repeat after restart. Reject wrong credentials and expired references. Test failed upload with no misleading successful path. Version the transfer protocol, enable per pool and revert to co-located workers if incompatible.

### [4 · Durable incident acceptance](https://github.com/anuragkmr45/sightline/issues/4)

**Gap and impact.** In the [blocked writer experiment](../benchmarks/README.md#when-storage-stops-draining), 43 of 300 eligible results overflowed. Increasing the channel size postpones saturation. Review history can diverge from what a supervisor saw.

**Change.** Give each incident a stable producer ID. Append it to a bounded durable journal before confirming acceptance. Write the event and acknowledgement state transactionally, retry idempotently and publish a persisted status. Keep [live overlays](../../application/relay/client_events.go) independent. Account for disk exhaustion, duplicate delivery and an unavailable SQLite writer. A journal sharing that writer needs explicit backpressure or an independent spool.

**Gate and rollout.** Replay the same 300 IDs through a stall and process restart. Require one persisted row per ID with no silent loss. Exercise a full disk, make rejection visible and measure p95 acknowledgement time. Shadow-write, compare IDs, then switch readers. Drain the journal before reverting.

### Access gate before any wider deployment

**Gap and impact.** [Broadcasts and shared queries](security-and-reliability.md#where-trust-changes) assume one trusted group. Multiple organizations or privileged worker controls need explicit access policy.

**Change.** Define operator, reviewer and service permissions. Authenticate internal routes, check workspace and object access consistently on HTTP, WebSocket subscriptions and file downloads, and replace long-lived image query tokens with scoped access. Reuse authenticated identity and node ownership. Plan a data migration for ambiguous ownership and revocation.

**Gate and rollout.** Test positive and negative access for every role across two isolated workspaces, including expired sessions, exports and live events. Require zero cross-workspace deliveries. Begin with private single-workspace deployments, compare policy decisions, then enforce. If checks fail, restrict traffic and return to isolated deployments.

## P1 — Trustworthy history

### [5 · Capture time and event order](https://github.com/anuragkmr45/sightline/issues/5)

**Gap and impact.** [Result handling](../../application/relay/cv/worker_registry.go#L642) can order events by arrival. A slow camera path can invert a journey.

**Change.** Propagate capture time, source sequence and clock origin through frame metadata, jobs, retries and sightings. Store receive and persist times separately. Reuse the [timeline ordering](../../application/relay/timeline.go#L478) with a stable tie-breaker. Detect skew. Mark historical rows with unknown origin.

**Gate and rollout.** Reverse responses and include ties, delayed retries and a clock reset. Compare reconstructed order with the fixture, measure skew and require deterministic paging. Dual-write optional fields first. Switch reads per site and fall back to marked arrival time.

### [6 · Retention that honors case locks](https://github.com/anuragkmr45/sightline/issues/6)

**Gap and impact.** The [age-based file helper](../../application/relay/cv/snapshot_manager.go#L53) lacks lock checks. Evidence can disappear under cleanup or accumulate indefinitely without scheduled enforcement.

**Change.** Join case, lock and snapshot references in a retention planner. Recheck during a coordinated mark-and-quarantine operation. Reuse [manifest hashes](../../application/relay/timeline_http.go#L631) and add an auditable deletion record. Protect files referenced by multiple cases and define what happens when a lock races removal.

**Gate and rollout.** Exercise expired, shared, active, unlocked and newly locked snapshots. Require every protected digest to remain accessible. Compare predicted and reclaimed bytes. Start with reports, then reversible quarantine. Pause cleanup and restore quarantined files before enabling permanent expiry.

### [7 · Recovery of interrupted jobs](https://github.com/anuragkmr45/sightline/issues/7)

**Gap and impact.** A [dispatcher timeout](../../engine/index.ts#L91) and an [adapter retry](../../engine/src/relay_worker_adapter.ts#L255) can disagree about ownership. Callback cleanup alone can strand a temporary image or leave an unresolved result.

**Change.** Add a shared attempt ID, deadline and terminal outcome. Centralize result, disconnect, timeout and cancellation cleanup. Reclaim orphan resources with leases. Depend on idempotent event acceptance. Account for late worker replies and live readers of a resource.

**Gate and rollout.** Kill a worker during a job, replay a late answer and restart the dispatcher. Require every job to have an outcome, no duplicate stored IDs and no files left after expiry. Compare retry counts and disk use in one pool. Disable new retries and drain leases before reverting.

### [8 · Measured detection coverage](https://github.com/anuragkmr45/sightline/issues/8)

**Gap and impact.** [Newest-frame selection](../../engine/src/relay_worker_adapter.ts#L48) can miss a brief event between samples. Increasing replicas can interrupt camera-local tracks.

**Change.** Instrument selected timestamps and skip reasons per camera. Compare fixed selection with a maximum-gap scheduler and sticky placement for [stateful tracking](../../engine/py/tracker.py). Depend on capture timestamps, labeled clips and a GPU budget. A burst policy can starve quieter cameras.

**Gate and rollout.** At fixed hardware and offered load, publish incident recall by duration, p95 selection gaps, false alerts per camera-hour and identity switches. Select a policy only if the predeclared coverage target holds for each camera without exceeding the latency budget. Shadow the scheduler and restore the old policy per camera if queues grow.

### Review an incident on a narrow screen

**Gap and impact.** At a 390-pixel viewport the expanded [workspace](../../application/app/src/components/Main.tsx) sidebar crowds the Investigate panel. A mobile reviewer can lose access to the alert and its controls. Reuse the existing [responsive event card](../assets/alert.png), collapse navigation by default at compact widths and preserve the selected event when rotating. Check focus handling and access to evidence controls.

**Gate and rollout.** At 360, 390 and 768 pixels, sign in, find an event, inspect an image and return to the same filter using touch and keyboard. Require no page clipping or hidden review actions. Enable the navigation change on compact screens first and keep a desktop layout fallback.

## P2 — Repeatable operations and scale

### Instrument the entire incident path

**Gap and impact.** [Worker counters](../../application/relay/system_api.go#L248) cannot tell an operator how long a single alert took. Extend frame, job and event correlation into capture-to-readable-image histograms and a synthetic probe. Use low-cardinality labels and keep identity and payload data out of metrics. Depend on synchronized clocks and agreed service objectives.

**Gate and rollout.** Inject missing frames, worker stalls and a failed snapshot. Identify the stage in each drill and report detection time, probe cost and false alarms. Enable sampled tracing on one site. Retain counters and turn sampling off if overhead is excessive.

### Repeatable releases and restores

**Gap and impact.** This checkout has component tests and scripts without a repository CI workflow covering the stack. Dependency drift or a broken image can escape. Run the [test matrix](../benchmarks/README.md#test-matrix) in clean CI, reconcile the Bun lockfile, add image smoke tests, then schedule an isolated [restore drill](security-and-reliability.md#backup-and-restore). Use disposable volumes, pinned dependencies and an optional accelerator runner.

**Gate and rollout.** Require repeatable clean installs, passing format and regression checks, and recovered IDs and image digests. Record cold build and restore times. Start in reporting mode and protect releases once stable. Keep the last verified image and a compatible data snapshot.

### Scale by camera ownership

**Gap and impact.** One relay owns in-memory bridges, frames and worker state. SQLite serializes writes. Adding stateless replicas alone can route a frame request away from its owner.

**Change.** First pin camera and tracker work to an owner. Measure [replica scaling](../../DOCKER_COMPOSE_GUIDE.md#scaling-and-smoke-tests), then partition sites across relays. Introduce leases, fenced handoff, private object storage and a shared event index only for demonstrated cross-site needs. Reuse pool IDs and durable event IDs. Watch hot cameras, bandwidth, stale leases and split ownership.

**Gate and rollout.** Replay at 4, 40 and 400 simulated cameras with the same per-camera distribution. Compare CPU, memory, queue delay, accepted IDs, track continuity and p95 history reads. Kill one owner. Require one active owner per camera after recovery and reconcile every accepted ID. Move a single site first, drain old owners and retain a route back.

## P3 — Human-reviewed automation

### Incident briefs and unusual activity

**Gap and impact.** Reviewing long histories takes operator time. Existing [query retrieval](../../application/relay/rag_kb.go) and timeline summaries can supply evidence, but relevance alone cannot validate a proposed conclusion.

**Change.** Start with deterministic handover templates. Evaluate optional local summaries with source links, then compare unusual-activity models with per-camera seasonal thresholds. Depend on permission filtering, reviewed examples and the [evaluation plan](intelligence.md#evaluation-plan). Bias, unsupported claims and extra latency are release risks.

**Gate and rollout.** Require human approval, traceability of statements and measured time saved at equal or better recall. Budget false alarms per camera-hour and reject models that displace live inference. Start offline, shadow a pilot and retain a switch back to templates and fixed thresholds.
