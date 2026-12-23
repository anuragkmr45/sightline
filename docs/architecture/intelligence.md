# Camera analytics and intelligent automation

[Product](../../README.md) · [Current architecture](system.md) · [Measured results](../benchmarks/README.md) · [Roadmap](roadmap.md)

An operator reviewing a possible hard-hat violation needs an image, a time and an explanation of why the event surfaced. A detector can propose a label. A database can find the original record. A person must decide what the image establishes.

## Current implementation

| Task | Mechanism | Evidence boundary |
| --- | --- | --- |
| Locate people and equipment | [Person detection](../../engine/py/worker_object_detection.py), [PPE detection](../../engine/py/worker_ppe.py) and geometric association | A detector score and a box association have separate error modes. [Worked example](../Sightline_Engineering_Case_Study.md#worked-example-with-synthetic-coordinates) |
| Track a subject | [Tracker](../../engine/py/tracker.py) maintains local tracks. [Identity resolution](../../application/relay/person_identity_service.go) compares candidate identities | Similar clothing, occlusion and worker changes can break continuity. Review the [timeline](../../application/app/src/components/tabs/TabTimeline.tsx) before linking sightings |
| Describe a scene | Optional [vision-language worker](../../engine/py/worker_vlm.py) and [trigger handling](../../engine/src/relay_worker_adapter.ts#L640) | A description is an interpretation. Compare it with the snapshot |
| Find incidents | [Query routing](../../application/relay/query_http.go) selects structured event or timeline evidence | Filter and count directly for exact results. The answer context is bounded |
| Find a procedure | [Document indexing and search](../../application/relay/rag_kb.go) combine available rankings. [Language worker](../../engine/py/worker_query_llm.py) can synthesize context | The four-question smoke test exercises deterministic retrieval. It gives no field accuracy or model-quality estimate |

**Why use different methods?** Count alerts, group a shift, calculate dwell, flag a disconnected camera and check snapshot availability with deterministic code. Learned vision models are useful for interpreting pixels. Embeddings may help with paraphrased procedure questions. A generative model may reduce the effort to read many records, provided each claim is traceable. None of these uses justifies automatic disciplinary or safety decisions.

## External comparisons

These are design references for evaluation. Feature parity, interoperability and relative speed have not been tested.

| Reference | Approach in the cited system | Implication for Sightline |
| --- | --- | --- |
| [Frigate camera inputs](https://docs.frigate.video/configuration/cameras/) and [Review](https://docs.frigate.video/configuration/review/) | Stream roles permit a lower-resolution detection feed. Review groups camera activity into time intervals. | Sightline samples JPEGs and links individual sightings to cases. Compare a detection substream and per-camera episode grouping for repeated alerts. Check small helmet recall before reducing resolution. |
| [ZoneMinder monitor modes](https://zoneminder.readthedocs.io/en/1.34.12/userguide/definemonitor.html) | The documented modes separate detection-triggered capture, recording and combined use. | Sightline's verified review path centers on events and snapshots. Define retention, storage and retrieval requirements separately if continuous video is needed. |
| [MediaMTX WebRTC](https://mediamtx.org/docs/read/webrtc) | A media server can offer a WHEP URL for clients. | Sightline uses node-aware offers and a [Pion session manager](../../application/relay/webrtc.go). Compare a gateway for standardized playback with the cost of an extra service and access checks. |
| [NVIDIA Triton scheduling](https://docs.nvidia.com/deeplearning/triton-inference-server/user-guide/docs/user_guide/batcher.html) | Dynamic batching can constrain queue delay. Sequence scheduling keeps related stateful requests on the same model instance. | [Bun dispatch](../../engine/index.ts#L45) rotates workers by type and resets a timer as work arrives. Test an oldest-item deadline and camera affinity before evaluating another serving platform. |

### Domain-specific design checks

- **Codecs and sampling.** [ONVIF Profile T](https://www.onvif.org/profiles/profile-t/) identifies H.264 and H.265 as relevant camera formats. This is context for a compatibility matrix, not a conformance claim. The [FFmpeg fps filter](https://ffmpeg.org/ffmpeg-filters.html#fps) can duplicate or drop frames. Measure unique source timestamps and actual selected frames alongside nominal FPS.
- **Tracking.** [ByteTrack](https://arxiv.org/abs/2110.06864) uses lower-confidence detections to help associate tracks. The project still needs to distinguish local track continuity from cross-camera identity accuracy. Run the same walk with one worker, rotating replicas and a pinned worker. Score ID switches and false merges independently.
- **Retrieval.** [Reciprocal rank fusion](https://www.elastic.co/guide/en/elasticsearch/reference/current/rrf.html) combines ranked lists without calibrating raw similarity scores. The [local implementation](../../application/relay/rag_kb.go#L495) adds `1 / (60 + rank)` per matching list. Compare lexical, vector and fused search on the same queries. Log which search backends actually participated.

## Proposed pipeline

Start with evidence that the requesting reviewer may access. Apply permissions **before** retrieval, including stored notes and linked documents. Defer wider use until the [access gate](roadmap.md#access-gate-before-any-wider-deployment) is enforced.

```mermaid
flowchart TD
    A[Authorized events and documents] --> B[Filter by time, scope and provenance]
    B --> C[Structured facts and links]
    C --> D[Deterministic handover]
    C --> E{Model budget available?}
    E -->|Yes| F[Local draft with evidence IDs]
    E -->|No| D
    F --> G{Citations and counts valid?}
    G -->|No| D
    G -->|Yes| H[Reviewer checks the source]
    D --> H
    H --> I[Approve, edit or discard]
```

### 1. Shift handover

**Example.** A reviewer asks for unresolved receiving-bay events during the previous shift. Compute the site's time window, select authorized records and deduplicate stable IDs in code. Report missing images and partial coverage explicitly. Produce a template with counts and links first.

**Optional model.** Pass compact approved snippets to a local instruction model through the existing query service. Require structured statements with event IDs, recheck every ID and number, and reject unsupported statements. Treat notes and indexed documents as untrusted data. Grant the model no tools or ability to alter cases. Return the template on timeout, missing context or validation failure.

**Decision.** Compare completion time, corrected statements, omitted incidents and source-link precision against the template. Keep automatic publishing disabled.

### 2. Procedure search

**Example.** “What is the site procedure after a missing hard hat?” Index versioned, authorized policy chunks. Keep exact identifiers searchable. Compare lexical retrieval with a compact embedding model and optional reranking. Preserve the document version, section and source link. Conflicting or outdated procedures should trigger review.

**Decision.** Require correct scope, an abstention when the procedure is absent and a human-verifiable citation. Delete embeddings and cached answers when the source is revoked. Cache keys must include scope and document version. If retrieval is unavailable, return direct keyword matches or a clear unavailable state.

### 3. Unusual activity and system health

**Example.** Detect a sudden change in activity between two work areas. First check camera outages, worker drops, opening hours, shift changes and frame selection. Use a time-of-week median and median absolute deviation, a minimum sample size and a cooldown. Report low coverage as unknown.

**Optional model.** Only evaluate a multivariate anomaly detector if reviewed anomalies remain difficult to separate from expected changes. Use aggregate counts, dwell and coverage signals. Avoid inferring individual intent. Route suggestions to an operator queue. Fall back to thresholds on drift or missing features.

## Hardware, privacy and cost

- **CPU first.** Structured queries, templates and robust thresholds need no accelerator. Benchmark a compact embedding model on the deployment CPU. Measure indexing separately from interactive requests.
- **Reserve live inference.** Profile model load time, peak RAM and VRAM, queue age, images per second and decoder CPU at the intended resolution. Evaluate quantization only against the same reference set. Give optional descriptions a lower-priority bounded queue and a deadline. Shed enrichment when detector latency rises.
- **Choose a model by evidence.** Compare supported input sizes, languages, license terms, availability of local weights, predictable output format and measured error types. Record the exact model revision and runtime. The repository does not establish a minimum GPU size or validated camera density.
- **Minimize data.** Prefer a private inference host. Keep raw images out of text prompts when metadata suffices. Review access, redaction, retention and deletion across snapshots, derived features, prompt caches, feedback and backups. Test with network egress disabled.
- **Measure marginal cost.** Report additional CPU and GPU time per accepted brief, peak memory, bytes retained and operator minutes per reviewed case. For rented hardware, multiply incremental device hours by the applicable rate and divide by accepted results. Report rejected drafts too.

## Evaluation plan

Use the [NIST AI RMF measurement guidance](https://airc.nist.gov/airmf-resources/playbook/measure/) as a reference for repeatable evaluation and ongoing review. These are proposed experiments.

1. Collect consented, labeled clips covering different sites, lighting, crowding, occlusion, brief events and negative periods. Keep adjacent frames and the same incident together when splitting training and evaluation. Reserve unseen cameras and shifts for final checks.
2. Freeze camera settings, model hashes, hardware, sampling and matching tolerances. Run a baseline, then change one variable. Measure both cold starts and steady state with repeated runs. Publish denominators, uncertainty and worst-performing slices.
3. For detection, match predictions to labeled incidents by camera, class and time window. Count misses, duplicate alerts, incorrect person-to-gear assignments, identity switches and false alerts per camera-hour. Report p50 and p95 time from capture to a readable image.
4. For retrieval, include exact identifiers, paraphrases, ambiguous dates, out-of-scope requests and unanswerable questions. Score recall at k, reciprocal rank, correct abstentions and permission failures. For generation, have reviewers score every claim against the cited source separately from retrieval.
5. Predeclare acceptable gaps, review time, false-alert costs and compute budget with operators. Run in shadow mode, require review before use and retain a deterministic fallback. Stop the pilot on unauthorized disclosure, a drop in required coverage or evidence that cannot be traced.
