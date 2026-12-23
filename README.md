# <img src="application/app/public/logo.svg" width="34" height="34" alt=""> Sightline

**Self-hosted camera monitoring and incident review for workplace teams.**

A supervisor sees an alert about a missing hard hat at the end of a shift. Which camera saw it? What was visible in the image? Where did the person appear next? Sightline brings live RTSP video, detection snapshots and a cross-camera timeline into one browser workspace.

[Product tour](#product-tour) · [Architecture](#how-it-works) · [Engineering](#engineering-highlights) · [Try it locally](#try-it-locally) · [Roadmap](#roadmap)

<picture>
  <source media="(max-width: 600px)" srcset="docs/assets/alert.png">
  <img src="docs/assets/events.png" alt="A hard-hat alert in Sightline Investigate with its warehouse camera, time, severity and snapshot">
</picture>

*[Full dashboard](docs/assets/events.png) with seeded events and fictional scenes. [Run this demo](docs/demo-images.md#run-the-dashboard-demo) · [Product walkthrough](deliverables/rendered/Sightline_Client_Demo_Pitch_Deck.pdf) · [Slides](deliverables/Sightline_Client_Demo_Pitch_Deck.pptx)*

**Status** · Development preview for a single trusted workspace. The relay and dashboard can be evaluated locally. The containerized camera-to-alert workflow is still being integrated. [Deployment guide](DOCKER_COMPOSE_GUIDE.md) · [Validation scope](docs/benchmarks/README.md)

## Product tour

**From an alert to a shift handover.** In this warehouse example, an operator opens **Investigate**, filters by camera and checks the image before escalating. **Timeline** groups related sightings across cameras. The operator can flag a false match, pin evidence to a case and generate a manifest for the next shift. **Performance** summarizes the events in the selected period.

![Timeline for a fictional operator, showing two camera lanes, a selected image and controls for reviewing a possible match](docs/assets/timeline.png)

<details>
<summary><strong>Explore the dashboard</strong> · Event analytics and worker controls</summary>

### Compare activity across cameras

Use camera, agent and severity filters to check which alerts contributed to the totals. The example uses four sample events. A count of recorded events does not establish how often the detector missed an incident.

![Performance dashboard with camera and severity filters, event totals and an hourly activity chart for the sample dataset](docs/assets/analysis.png)

### Configure analysis

An agent describes what to look for and which cameras it covers. The control workspace shows the available pipelines and their runtime state. Starting a local process requires the managed launch environment described in the [operator guide](DOCKER_COMPOSE_GUIDE.md#native-development).

![Control workspace showing PPE, person detection, situational awareness and the optional question-answering worker](docs/assets/control.png)

</details>

Other illustrative uses include reviewing a receiving-bay visit at a distribution center or tracing activity between work areas in a factory. Teams can start with a time, camera or event instead of scanning each feed manually. The operator makes the final assessment.

## How it works

![A camera node sends RTSP traffic to a Go relay. One path serves browser video over WebRTC. A separate sampling path sends images through the adapter and inference workers, returning events and snapshots to the relay.](docs/assets/frame-path.svg)

The live player and detector have different timing needs. The relay can deliver video while the adapter selects recent frames for inference. A box on a live image can be transient. A reviewable event needs a camera, a time and a durable reference to its evidence.

| Component | Responsibility |
| --- | --- |
| [Go camera node](application/node/) | Opens an outbound WebSocket and carries multiple camera connections over it. |
| [Go relay](application/relay/) | Bridges RTSP, negotiates WebRTC with Pion, samples JPEGs with FFmpeg and routes assigned work. |
| [Bun and TypeScript](engine/) | Fetch selected frames, correlate jobs and distribute batches to Python workers over CBOR WebSockets. |
| [Python vision workers](engine/py/) | Detect people and protective equipment, track observations and optionally enrich results. |
| [SQLite and snapshots](application/relay/database.go) | Store events, sightings and review history. JPEG evidence lives in separate files. |
| [SolidJS and Vite](application/app/src/) | Combine live updates, incident search, case review and analytics in the browser. |

[Trace a frame and a query](docs/architecture/system.md) · [Read the engineering cases](docs/Sightline_Engineering_Case_Study.md) · [Inspect the full reference](SIGHTLINE_ARCHITECTURE.md)

## Engineering highlights

[Eight case studies](docs/Sightline_Engineering_Case_Study.md) follow the implementation from camera transport to evidence retrieval, including alternatives, failure modes and tests.

| Question | What the implementation does |
| --- | --- |
| How does a browser reach a camera behind a node? | A [loopback TCP bridge](application/relay/bridge_tcp_proxy.go) adapts the multiplexed connection for media libraries. [WebRTC negotiation](application/relay/webrtc.go) can reuse a compatible producer or transcode video. |
| How do detectors share work? | The [relay](application/relay/cv/worker_registry.go) groups camera assignments by worker pool. The [adapter](engine/src/relay_worker_adapter.ts) can discard stale work before downloading image bytes. |
| What happens when two people overlap? | The [PPE worker](engine/py/worker_ppe.py) assigns a detection to a candidate person. [Timeline review](application/relay/timeline.go) lets an operator correct associations. |
| Can a replay duplicate sightings? | A [deduplication key and upsert](application/relay/timeline.go#L68) reconcile observations with stable event, identity and track IDs. |
| Does every question require a model? | [Event queries](application/relay/query_http.go) can be answered from records. Document questions can use [ranked retrieval](application/relay/rag_kb.go) and an optional local language service. |

### Measured locally

| Experiment | Result |
| --- | --- |
| Four simulated cameras, two scripted adapters | **10 of 10 replays** verified 40 JPEG fetches and all 8 flagged event IDs per run. |
| One adapter leaves between rounds | The remaining adapter received **8 of 8** subsequent batches after the registry updated. |
| Latest 20 IDs from 20,000 synthetic sightings | **30.3 µs** indexed versus **1,136.7 µs** with a forced scan. Same ordered IDs, warm SQLite reads. |
| Full timeline records for the same identity | **153.1 µs** median of three run medians for the Go database method. |

These measurements describe routing and local database work. [Methods, controls, failure tests and raw results](docs/benchmarks/README.md) include the stalled-writer experiment and the distinction between camera FPS and actual inference coverage.

## Try it locally

**Prefer to explore visually?** [Start a disposable dashboard with four example events](docs/demo-images.md#run-the-dashboard-demo) using Go and Bun. Sign in locally, inspect the warehouse alert and follow the timeline across two cameras.

The quickest evaluation uses Go 1.24, Git, a C compiler for SQLite and local loopback sockets. It runs the real relay worker protocol against a temporary database. No camera, GPU or model download is needed.

```bash
git clone https://github.com/anuragkmr45/sightline.git
cd sightline/application/relay
CGO_ENABLED=1 go test -count=1 -timeout=90s -v ../../docs/verification/relay_flow_test.go
```

Look for the following line in the test output.

```text
Verified JPEG fetches=40 results=40 stored alerts=8 write failures=0 write queue drops=0
```

<details>
<summary><strong>Build and test the components</strong> · Run from the repository root</summary>

```bash
(cd application/node && go test ./...)
(cd application/relay && CGO_ENABLED=1 go test ./...)
(cd application/app && bun install && bun run build)
(cd engine && bun install && bun test src)
```

The [test matrix](docs/benchmarks/README.md#test-matrix) includes Python checks, the engine build and reproduction details. The [operator guide](DOCKER_COMPOSE_GUIDE.md) covers local startup, Docker Compose profiles, optional GPU workers, the RTSP demo and upgrades.

</details>

### Operating boundary

Run one trusted workspace on a private network. Browser sessions use signed tokens. Some event queries share workspace data. Keep worker listeners private, set deployment-specific secrets and back up the database **and** snapshot files. The interface can show an event before storage succeeds. [Security, failure handling and recovery](docs/architecture/security-and-reliability.md)

## Roadmap

The next milestone is a fresh installation that can record a camera alert, restart and retrieve the matching image. The following are planned outcomes.

| Priority | Outcome |
| --- | --- |
| **P0** | First camera, working inference, retrievable evidence and durable alert writes |
| **P1** | Correct event ordering, lock-aware retention, interrupted-job recovery and measured detector coverage |
| **P2** | Per-camera observability, repeatable releases and measured scale-out |
| **P3** | Human-reviewed incident summaries and experimental detection of unusual activity |

[Delivery plan and acceptance tests](docs/architecture/roadmap.md) · [AI evaluation and industry comparisons](docs/architecture/intelligence.md)

## Documentation and contributions

- **Start with the code** · [Node entry point](application/node/cmd/sightline/main.go) · [Relay entry point](application/relay/cmd/relay/main.go) · [Job dispatcher](engine/index.ts) · [Dashboard](application/app/src/App.tsx)
- **Run the system** · [Deployment and configuration](DOCKER_COMPOSE_GUIDE.md) · [Relay API](application/relay/README.md) · [Worker setup](engine/README.md) · [Dashboard hosting](application/app/README.md)
- **Check a change** · Choose an [open issue](https://github.com/anuragkmr45/sightline/issues), reproduce it with synthetic inputs and add a focused regression test. In the pull request, describe the affected workflow, failure behavior and checks run. Include sanitized captures for interface changes. Keep credentials, camera footage and model weights out of Git.

### Credits and licenses

Sightline adapts a camera platform credited to Hexmon Technology. Changes on 23 December 2026 include branding, configurable site and contact settings, compatibility with saved worker assignments, local RTSP demos and portable tests.

The [application](application/LICENSE) and [engine](engine/LICENSE) include GNU AGPL v3 license texts. The [dashboard package manifest](application/app/package.json) lists MIT. Confirm the intended scope of that entry before redistribution. The bundled [Transformers library](engine/py/transformers/LICENSE) has its own license. See [credits and notices](application/app/public/notices.html). Configure `VITE_SOURCE_URL` with the corresponding source for a deployed version before enabling remote access.
